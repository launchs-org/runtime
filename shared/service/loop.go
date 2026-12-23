// Package service は、reconciler と watcher が共通で使う、リーダーの間の仕事の繰り返しを持つ。
// 仕事そのもの(Step)は、サービスごとに足す。
package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/launchs-org/shared/model"
)

// ClusterIdentifier は、つないでいるクラスタの ID を返す。
type ClusterIdentifier interface {
	ClusterUID(ctx context.Context) (string, error)
}

// ClusterVerifier は、DB に記録したクラスタと、今のクラスタが同じかを確かめる。
type ClusterVerifier interface {
	Verify(ctx context.Context, actualUID string) error
}

// Step は1回分の仕事(例: Tenant を反映する、DB に無いものを消す)。
// 段階 1 以降で、リソースごとに足していく。
type Step interface {
	// Name はログに出す名前。
	Name() string
	// Run は1回分の仕事をする。失敗しても次の回でやり直すので、エラーはログに出すだけにする。
	Run(ctx context.Context) error
}

// ChangeStep は、変わった1つだけを見直せる Step。関係の無い種類なら、何もせず nil を返す。
type ChangeStep interface {
	Step
	RunFor(ctx context.Context, change model.Change) error
}

// Loop は、決まった間隔で Step を順に動かす。Queue があれば、変わったものだけを、間隔を待たずに見直す。
type Loop struct {
	name       string // サービスの名前(ログ用)
	identifier ClusterIdentifier
	verifier   ClusterVerifier
	steps      []Step
	interval   time.Duration
	tracer     trace.Tracer // 仕事1回ごとの区間を作る(既定は何も記録しない)
	queue      *Queue       // 見直すもの。nil なら間隔だけで動く
}

// NewLoop は Loop を作る。name はログに出すサービスの名前、interval は仕事を繰り返す間隔。
// identifier と verifier が nil なら、クラスタの確認をしない(logger のように、Kubernetes を使わないサービスのため)。
func NewLoop(name string, identifier ClusterIdentifier, verifier ClusterVerifier, steps []Step, interval time.Duration) *Loop {
	return &Loop{
		name: name, identifier: identifier, verifier: verifier, steps: steps, interval: interval,
		tracer: noop.NewTracerProvider().Tracer("launchs.loop"),
	}
}

// Watch は、queue に積まれたものを、間隔を待たずに1つずつ見直すようにする。
// 間隔ごとに全部を見直すのも続ける(DB の変化と、時間がたつだけで変わる判断は積まれず、失敗したものと取りこぼしも拾うため)。
func (loop *Loop) Watch(queue *Queue) *Loop {
	loop.queue = queue
	return loop
}

// Instrument は、仕事1回ごとの区間を記録する提供者を設定する。
// 引数を増やさずに後から足せるよう、NewLoop とは別にしている。
func (loop *Loop) Instrument(tracerProvider trace.TracerProvider) *Loop {
	loop.tracer = tracerProvider.Tracer("launchs.loop")
	return loop
}

// Run はリーダーになったときに呼ばれ、leaderCtx が終わるまで仕事を繰り返す。
//
// 始める前に、DB とクラスタの組み合わせをもう一度確かめる。違うクラスタを見たまま動くと、
// 「DB に無いもの」を全部消してしまうので、違えばエラーを返してプロセスを止める(何もしない)。
// 起動してからリーダーになるまでの間に、接続先が変わることは無いはずだが、念のため毎回確かめる。
func (loop *Loop) Run(leaderCtx context.Context) error {
	if err := loop.verifyCluster(leaderCtx); err != nil {
		return err
	}

	var ready <-chan struct{}
	if loop.queue != nil {
		// 最初に全部を見直す前から受け取る。見直している間の変化を、取りこぼさないため
		loop.queue.Open()
		defer loop.queue.Close()
		ready = loop.queue.Ready()
	}
	ticker := time.NewTicker(loop.interval)
	defer ticker.Stop()
	loop.runSteps(leaderCtx)
	for {
		select {
		case <-leaderCtx.Done():
			return nil
		case <-ticker.C:
			loop.runSteps(leaderCtx)
		case <-ready:
			// 1つずつにするのは、変化が続いても、間隔ごとの見直しと停止を待たせないため
			if change, ok := loop.queue.Take(); ok {
				loop.runFor(leaderCtx, change)
			}
		}
	}
}

// runFor は、変わった1つだけを、見直せる Step に順に渡す。
func (loop *Loop) runFor(ctx context.Context, change model.Change) {
	for _, step := range loop.steps {
		changeStep, ok := step.(ChangeStep)
		if !ok || ctx.Err() != nil {
			continue
		}
		loop.runStep(ctx, step.Name(), func(ctx context.Context) error { return changeStep.RunFor(ctx, change) })
	}
}

// verifyCluster は DB とクラスタの組み合わせを確かめる。
func (loop *Loop) verifyCluster(ctx context.Context) error {
	if loop.identifier == nil || loop.verifier == nil {
		return nil
	}
	clusterUID, err := loop.identifier.ClusterUID(ctx)
	if err != nil {
		return fmt.Errorf("クラスタの ID の取得: %w", err)
	}
	return loop.verifier.Verify(ctx, clusterUID)
}

// runSteps は Step を順に1回ずつ動かす。1つが失敗しても、残りは動かす。
// 1つのリソースの失敗で、他のリソースの反映が止まらないようにするため。
func (loop *Loop) runSteps(ctx context.Context) {
	for _, step := range loop.steps {
		if ctx.Err() != nil {
			return
		}
		loop.runStep(ctx, step.Name(), step.Run)
	}
}

// runStep は、名前が name の仕事 run を1回動かし、1回ごとに区間を作る。失敗したら区間にエラーを付ける。
func (loop *Loop) runStep(ctx context.Context, name string, run func(ctx context.Context) error) {
	stepCtx, span := loop.tracer.Start(ctx, loop.name+" "+name)
	defer span.End()
	if err := run(stepCtx); err != nil && ctx.Err() == nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "仕事に失敗しました")
		slog.WarnContext(stepCtx, "仕事に失敗しました。次の回でやり直します", "service", loop.name, "step", name, "error", err)
	}
}
