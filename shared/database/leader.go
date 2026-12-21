package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/metric"
	"gorm.io/gorm"
)

// 既定の間隔。テストでは LeaderOptions で短くする。
const (
	defaultRetryInterval = 5 * time.Second // リーダーになれなかったとき、次に試すまでの間隔
	defaultCheckInterval = 5 * time.Second // リーダーの間、ロックを持つ接続が生きているかを確かめる間隔
)

// LeaderOptions はリーダーの選出の間隔を変える(テスト用)。0 なら既定値を使う。
type LeaderOptions struct {
	RetryInterval time.Duration
	CheckInterval time.Duration
}

// Leader は PostgreSQL のロック(pg_advisory_lock)で、同じ名前のサービスの中からリーダーを1台だけ選ぶ。
//
// reconciler と watcher は複数台で動かしてよいが、実際に仕事をするのはリーダーの1台だけにする。
// 2台が同時に Kubernetes や DB を書き換えると、同じものを二重に作ったり、変更がぶつかったりするため。
//
// ロックは接続に結び付いているので、リーダーが止まったり接続が切れたりすると、PostgreSQL がロックを外し、
// 別の1台がリーダーになる。ただし PostgreSQL が切断に気づくまでの間は、古いリーダーと新しいリーダーが
// 同時に動くことがある。その間も壊れないように、Kubernetes の更新は resourceVersion 付き、DB の更新は行ロック付きで行う。
type Leader struct {
	db            *sql.DB
	name          string // サービスの名前(ログとロックの鍵に使う)
	key           int64  // pg_advisory_lock の鍵
	retryInterval time.Duration
	checkInterval time.Duration
	active        atomic.Bool // いまリーダーか(メトリクスが別の goroutine から読むので atomic にする)
}

// NewLeader はリーダーの選出を作る。name が同じサービスどうしで、リーダーを1台だけ選ぶ。
func NewLeader(gormDB *gorm.DB, name string, options LeaderOptions) (*Leader, error) {
	if name == "" {
		return nil, errors.New("リーダーの名前が空です")
	}
	// ロックを持ち続ける専用の接続を取り出すため、GORM の内側のコネクションプールを使う
	sqlDB, err := gormDB.DB()
	if err != nil {
		return nil, fmt.Errorf("コネクションプールの取得: %w", err)
	}
	leader := &Leader{
		db:            sqlDB,
		name:          name,
		key:           leaderKey(name),
		retryInterval: options.RetryInterval,
		checkInterval: options.CheckInterval,
	}
	if leader.retryInterval <= 0 {
		leader.retryInterval = defaultRetryInterval
	}
	if leader.checkInterval <= 0 {
		leader.checkInterval = defaultCheckInterval
	}
	return leader, nil
}

// Observe は、リーダーかどうか(リーダーなら 1、そうでなければ 0)をメトリクスに出す。
// 2台のうちどちらがリーダーか、リーダーがいない時間があるかを、外から見られるようにするため。
func (leader *Leader) Observe(meterProvider metric.MeterProvider) error {
	gauge, err := meterProvider.Meter("launchs.leader").Int64ObservableGauge("launchs.leader.active",
		metric.WithDescription("リーダーなら 1、そうでなければ 0"))
	if err != nil {
		return fmt.Errorf("リーダーのメトリクスの作成: %w", err)
	}
	_, err = meterProvider.Meter("launchs.leader").RegisterCallback(func(_ context.Context, observer metric.Observer) error {
		var value int64
		if leader.active.Load() {
			value = 1
		}
		observer.ObserveInt64(gauge, value)
		return nil
	}, gauge)
	if err != nil {
		return fmt.Errorf("リーダーのメトリクスの登録: %w", err)
	}
	return nil
}

// leaderKey はサービスの名前から pg_advisory_lock の鍵(64 ビットの整数)を作る。
// 他の用途のロックとぶつからないよう、名前の前に launchs の印を付けてからハッシュにする。
func leaderKey(name string) int64 {
	hasher := fnv.New64a()
	// fnv の Write はエラーを返さない(hash.Hash の決まりで、常に nil)
	_, _ = hasher.Write([]byte("launchs.org/leader/" + name))
	return int64(hasher.Sum64())
}

// Run は ctx が終わるまで、リーダーになるのを試し続ける。
// リーダーになったら work を呼ぶ。リーダーでなくなったら(ロックを持つ接続が切れたら)、
// work に渡した context を終わらせ、work が戻るのを待ってから、またリーダーになるのを試す。
//
// work がエラーを返したら、Run もそのエラーを返す(呼び出し元はプロセスを止め、Docker などに再起動させる)。
// ctx が終わったら nil を返す。
func (leader *Leader) Run(ctx context.Context, work func(leaderCtx context.Context) error) error {
	for {
		acquired, err := leader.runOnce(ctx, work)
		if err != nil {
			return err
		}
		// ctx が終わったら止める(止めるのは正常な終わり方なので、エラーにしない)
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		if !acquired {
			// 他の1台がリーダーなので、少し待ってから試し直す
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(leader.retryInterval):
			}
		}
	}
}

// runOnce はリーダーになるのを1回試し、なれたら、リーダーでなくなるまで work を動かす。
// 戻り値の acquired は、リーダーになれたかどうか。
func (leader *Leader) runOnce(ctx context.Context, work func(leaderCtx context.Context) error) (acquired bool, err error) {
	// ロックは接続に結び付くので、コネクションプールから専用の接続を1本取り出して持ち続ける
	conn, err := leader.db.Conn(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return false, nil
		}
		// DB に一時的につながらないだけなら、リーダーになれなかったとして試し直す
		slog.WarnContext(ctx, "リーダーの選出のための接続に失敗しました", "service", leader.name, "error", err)
		return false, nil
	}
	// ロックを持ったままの接続がプールに戻ると、他の処理がその接続を使い続け、ロックが外れなくなる。
	// そこで、使い終わった接続は必ず捨てる(プールに戻さない)。
	defer discardConn(conn)

	// 待たずに試す(取れなければすぐ false が返る)
	if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", leader.key).Scan(&acquired); err != nil {
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "リーダーのロックの取得に失敗しました", "service", leader.name, "error", err)
		}
		return false, nil
	}
	if !acquired {
		return false, nil
	}

	slog.InfoContext(ctx, "リーダーになりました", "service", leader.name)
	leader.active.Store(true)
	defer leader.active.Store(false)
	leaderCtx, cancelLeader := context.WithCancel(ctx)
	defer cancelLeader()

	// ロックを持つ接続が生きているかを確かめ続け、切れたら work を止める
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		leader.monitor(leaderCtx, conn, cancelLeader)
	}()

	workErr := work(leaderCtx)
	// work が先に戻った場合も、見張りを止めてから接続を捨てる
	cancelLeader()
	<-monitorDone

	if ctx.Err() != nil {
		slog.InfoContext(ctx, "停止するので、リーダーをやめます", "service", leader.name)
		return true, nil
	}
	if workErr != nil && !errors.Is(workErr, context.Canceled) {
		return true, workErr
	}
	slog.WarnContext(ctx, "リーダーでなくなりました。もう一度リーダーになるのを試します", "service", leader.name)
	return true, nil
}

// monitor はロックを持つ接続に、間隔を空けて問い合わせる。応答が無ければ、リーダーでなくなったとみなす。
// 接続が切れると PostgreSQL がロックを外し、別の1台がリーダーになるので、こちらはすぐに仕事を止める。
func (leader *Leader) monitor(leaderCtx context.Context, conn *sql.Conn, cancelLeader context.CancelFunc) {
	ticker := time.NewTicker(leader.checkInterval)
	defer ticker.Stop()
	for {
		select {
		case <-leaderCtx.Done():
			return
		case <-ticker.C:
			// 応答を待つのは確かめる間隔まで。それより遅ければ切れたとみなす
			checkCtx, cancelCheck := context.WithTimeout(leaderCtx, leader.checkInterval)
			_, err := conn.ExecContext(checkCtx, "SELECT 1")
			cancelCheck()
			if err != nil && leaderCtx.Err() == nil {
				slog.WarnContext(leaderCtx, "リーダーのロックを持つ接続が切れました", "service", leader.name, "error", err)
				cancelLeader()
				return
			}
		}
	}
}

// discardConn は接続をプールに戻さずに閉じる。
// Raw の中で driver.ErrBadConn を返すと、database/sql はその接続を捨てる。
// 閉じた接続のロックは PostgreSQL が外す。
func discardConn(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	_ = conn.Close()
}
