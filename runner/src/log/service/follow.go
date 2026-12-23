package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/launchs-org/runner/log/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// logReadTimeout は、追尾の1回の読み込みを待つ上限。DB が固まっても、追尾を持ったままにしないため。
const logReadTimeout = 10 * time.Second

// LogTail は、追尾が必要とするログの読み出し(repository が満たす)。
type LogTail interface {
	// Horizon は、この番号より前のトランザクションがすべて終わっている、という番号を返す。
	Horizon(ctx context.Context) (uint64, error)
	// ReadAfter は、after より後の行を (xid、id) の順に、上限まで返す。
	ReadAfter(ctx context.Context, query model.LogQuery, after model.LogPosition) (model.LogBatch, error)
}

// FollowTiming は、追尾の間隔。
type FollowTiming struct {
	Poll      time.Duration // 新しい行を読む間隔
	Keepalive time.Duration // 何も無くても位置を送る間隔
	Linger    time.Duration // Workload が消えてから閉じるまで。最後の行がまだ届いていないことがあるため
}

// LogFollowSettings は、LogFollowService が使う部品。
type LogFollowSettings struct {
	Tail      LogTail
	Workloads LogWorkloadReader
	Metrics   *FollowMetrics
	Timing    FollowTiming
	Max       int // この runner の同時の追尾の上限
	Now       func() time.Time
}

// LogFollowService はログの追尾の手順を組み立てる。
type LogFollowService struct {
	settings LogFollowSettings
	lock     sync.Mutex // active を守る
	active   int
	stop     chan struct{} // 閉じると、すべての追尾が終わる
	stopOnce sync.Once
}

// NewLogFollowService は LogFollowService を作る。
func NewLogFollowService(settings LogFollowSettings) *LogFollowService {
	return &LogFollowService{settings: settings, stop: make(chan struct{})}
}

// Close は、すべての追尾を終わらせる。runner の停止は、処理中の要求が終わるのを待つだけなので、こちらから閉じる。
func (svc *LogFollowService) Close() {
	svc.stopOnce.Do(func() { close(svc.stop) })
}

// Follow は、Workload のログを sink に送り続ける。
// 相手が切れるか、runner が止まるか、Workload が消えると nil を返す。
// sink に何も送る前のエラー(入力の不正、Workload が無い、上限)は、そのまま応答にできる。
func (svc *LogFollowService) Follow(ctx context.Context, id sharedmodel.WorkloadID, input model.LogQueryInput, lastEventID string, sink model.LogSink) error {
	follow, err := model.NewLogFollow(input, lastEventID)
	if err != nil {
		return err
	}
	tenantID, err := svc.settings.Workloads.WorkloadTenant(ctx, id)
	if err != nil {
		return fmt.Errorf("Workload の取得: %w", err)
	}
	follow.Query.TenantID, follow.Query.WorkloadID = tenantID, id

	if !svc.acquire() {
		return model.ErrTooManyLogFollows
	}
	started := svc.settings.Now()
	svc.settings.Metrics.opened(ctx)
	defer func() {
		svc.release()
		svc.settings.Metrics.closed(context.WithoutCancel(ctx), svc.settings.Now().Sub(started))
	}()

	err = svc.stream(ctx, follow, sink)
	// 相手が切ったことによる失敗は、追尾の普通の終わり方
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// acquire は、追尾の枠を1つ取る。上限なら false。
func (svc *LogFollowService) acquire() bool {
	svc.lock.Lock()
	defer svc.lock.Unlock()
	if svc.active >= svc.settings.Max {
		return false
	}
	svc.active++
	return true
}

// release は、追尾の枠を返す。
func (svc *LogFollowService) release() {
	svc.lock.Lock()
	defer svc.lock.Unlock()
	svc.active--
}

// tailState は、1本の追尾の進み具合。
type tailState struct {
	position model.LogPosition // ここまで送った(または、合う行が無いと確かめた)
	sentAt   time.Time         // 最後に何かを送った時刻
	closeAt  time.Time         // Workload が消えたのを見た後の、閉じる時刻。消えていなければゼロ
}

// stream は、始まりの位置を送ってから、新しい行を読んで送り続ける。
func (svc *LogFollowService) stream(ctx context.Context, follow model.LogFollow, sink model.LogSink) error {
	position, err := svc.start(ctx, follow)
	if err != nil {
		return err
	}
	// 1行も届かないうちに切れても続きから取れるように、始まりの位置を先に送る
	if err := sink.Position(position); err != nil {
		return err
	}
	state := tailState{position: position, sentAt: svc.settings.Now()}
	for {
		batch, err := svc.read(ctx, follow.Query, state.position)
		if err != nil {
			return err
		}
		closing, err := svc.deliver(batch, &state, sink)
		if err != nil || closing || !svc.wait(ctx, batch.Full) {
			return err
		}
	}
}

// deliver は、読んだ結果を送り、位置を進める。追尾を閉じるときは true。
func (svc *LogFollowService) deliver(batch model.LogBatch, state *tailState, sink model.LogSink) (bool, error) {
	now := svc.settings.Now()
	if len(batch.Entries) > 0 {
		if err := sink.Entries(batch.Entries); err != nil {
			return false, err
		}
		last := batch.Entries[len(batch.Entries)-1]
		state.position, state.sentAt = model.LogPosition{Xid: last.Xid, ID: last.ID}, now
	}
	// 読み切ったので、絞り込みに合わない行を次も読み直さないよう、位置を進める
	if horizon := (model.LogPosition{Xid: batch.Horizon}); !batch.Full && horizon.After(state.position) {
		state.position = horizon
	}
	if !batch.Alive && state.closeAt.IsZero() {
		state.closeAt = now.Add(svc.settings.Timing.Linger)
	}
	closing := !batch.Full && !state.closeAt.IsZero() && !now.Before(state.closeAt)
	if closing || now.Sub(state.sentAt) >= svc.settings.Timing.Keepalive {
		if err := sink.Position(state.position); err != nil {
			return false, err
		}
		state.sentAt = now
	}
	return closing, nil
}

// start は、読み始める位置を決める。Last-Event-ID があればそこから、since があれば最初から(時刻で絞る)、
// どちらも無ければ、今から。
func (svc *LogFollowService) start(ctx context.Context, follow model.LogFollow) (model.LogPosition, error) {
	if follow.Resume != nil {
		return *follow.Resume, nil
	}
	if follow.Query.Since != nil {
		return model.LogPosition{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, logReadTimeout)
	defer cancel()
	horizon, err := svc.settings.Tail.Horizon(ctx)
	if err != nil {
		return model.LogPosition{}, fmt.Errorf("追尾の始まりの位置の取得: %w", err)
	}
	return model.LogPosition{Xid: horizon}, nil
}

// read は、上限の時間つきで1回読む。
func (svc *LogFollowService) read(ctx context.Context, query model.LogQuery, after model.LogPosition) (model.LogBatch, error) {
	ctx, cancel := context.WithTimeout(ctx, logReadTimeout)
	defer cancel()
	batch, err := svc.settings.Tail.ReadAfter(ctx, query, after)
	if err != nil {
		return model.LogBatch{}, fmt.Errorf("ログの読み出し: %w", err)
	}
	return batch, nil
}

// wait は、次に読むまで待つ。残りがあるときは待たない。追尾を続けないなら false。
func (svc *LogFollowService) wait(ctx context.Context, more bool) bool {
	delay := svc.settings.Timing.Poll
	if more {
		delay = 0
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-svc.stop:
		return false
	case <-timer.C:
	}
	// 停止と時間が同時に来たときは、停止を優先する(残りがある間、止まらなくならないように)
	select {
	case <-svc.stop:
		return false
	default:
		return ctx.Err() == nil
	}
}
