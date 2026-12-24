// Package service は、Workload(job を含む) の様子を DB に書き戻す手順を持つ。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/launchs-org/watcher/base/rule"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/workload/model"
)

// WorkloadStore は、Workload の読み書き(repository が満たす)。
// watcher が書くのは状態の列(status、reasons、ready_count、observed_spec_version、observed_generation)と、消え終わった行の削除だけ。
type WorkloadStore interface {
	// List は、DB にあるすべての long_running の Workload を返す。only があれば、その ID のものだけ。
	List(ctx context.Context, only ...sharedmodel.WorkloadID) ([]model.Workload, error)
	// UpdateState は、判断した状態を1回の更新で書き、event があれば、同じトランザクションで履歴に足す。
	UpdateState(ctx context.Context, id sharedmodel.WorkloadID, state model.WorkloadState, event *model.WorkloadEvent) error
	// Delete は、消え終わった Workload の行を消す。
	Delete(ctx context.Context, id sharedmodel.WorkloadID) error
}

// WorkloadObserver は、Kubernetes にある Workload のものの様子を読む(cluster が満たす。読むだけ)。
type WorkloadObserver interface {
	ObserveWorkload(ctx context.Context, workload model.Workload) (model.WorkloadObservation, error)
	// ObserveFailedInstances は、失敗で終わった Instance(追い出されたものなど)を返す。足りていない間だけ呼ぶ。
	ObserveFailedInstances(ctx context.Context, workload model.Workload) ([]model.InstanceObservation, error)
}

// WorkloadStep は、Workload の状態を DB に書き戻す仕事(shared/service の Step)。
type WorkloadStep struct {
	store    WorkloadStore
	observer WorkloadObserver
	now      func() time.Time // 時計。判断に今の時刻が要るので、テストで決められるよう外から受け取る
}

// NewWorkloadStep は WorkloadStep を作る。
func NewWorkloadStep(store WorkloadStore, observer WorkloadObserver, now func() time.Time) *WorkloadStep {
	return &WorkloadStep{store: store, observer: observer, now: now}
}

// Name はログと区間に出す、仕事の名前。
func (step *WorkloadStep) Name() string {
	return "workload"
}

// Run は、すべての Workload の状態を確かめて書き戻す。
// 1つの Workload の失敗で、他の Workload を止めない。失敗は集めて返し、次の回でやり直す。
func (step *WorkloadStep) Run(ctx context.Context) error {
	return step.observeAll(ctx)
}

// RunFor は、変わった1つだけを確かめて書き戻す。
func (step *WorkloadStep) RunFor(ctx context.Context, change sharedmodel.Change) error {
	if change.Kind != sharedmodel.ChangeWorkload {
		return nil
	}
	return step.observeAll(ctx, sharedmodel.WorkloadID(change.ID))
}

// observeAll は、only のもの(無ければ全部)を1つずつ確かめる。
func (step *WorkloadStep) observeAll(ctx context.Context, only ...sharedmodel.WorkloadID) error {
	workloads, err := step.store.List(ctx, only...)
	if err != nil {
		return fmt.Errorf("Workload の一覧の読み込み: %w", err)
	}
	var failures []error
	for _, workload := range workloads {
		if err := sharedmodel.CachedFirst(ctx, func(ctx context.Context) error { return step.observe(ctx, workload) }); err != nil {
			failures = append(failures, fmt.Errorf("Workload %s の確認: %w", workload.ID, err))
		}
	}
	return errors.Join(failures...)
}

// observe は1つの Workload の様子を見て、必要なら DB に書く。
//
//   - Tenant が削除中: 何もしない(namespace ごと消え、行は Tenant の行と一緒に消える)
//   - 削除を受け付けている: Deployment が無く、終わっていない Instance も無ければ行を消す。Foreground で消えるので、
//     Deployment が無いことは、ConfigMap、Secret、Service も消え終わったことを表す。読めなければ、行は残す
//   - それ以外: 状態を判断し、DB と違うときだけ書く
func (step *WorkloadStep) observe(ctx context.Context, workload model.Workload) error {
	if workload.Action() == rule.ActionSkip {
		return nil
	}
	observation, err := step.observer.ObserveWorkload(ctx, workload)
	if err != nil {
		return err
	}
	if workload.Action() == rule.ActionFinishDelete {
		// Deployment が無く、動いている Instance も無いときだけ消え終わりとみなす
		// (Deployment が先に消えても、Instance が残っている間は、行を残す)
		if observation.Found || observation.InstanceCount > 0 {
			return nil
		}
		if err := sharedmodel.RequireLive(ctx); err != nil {
			return err
		}
		slog.InfoContext(ctx, "消え終わった Workload の行を削除します", "workload_id", workload.ID.String(), "tenant_id", workload.TenantID.String())
		return step.store.Delete(ctx, workload.ID)
	}
	now := step.now()
	state := observation.Judge(workload, now)
	if state.NeedsFailedInstances {
		// 足りていない間だけ、追い出された Instance も読んで、もう一度判断する(普段は読む量を増やさないため)
		failed, err := step.observer.ObserveFailedInstances(ctx, workload)
		if err != nil {
			return err
		}
		observation.Instances = append(observation.Instances, failed...)
		state = observation.Judge(workload, now)
	}
	if workload.Matches(state) {
		return nil
	}
	if err := sharedmodel.RequireLive(ctx); err != nil {
		return err
	}
	slog.InfoContext(ctx, "Workload の状態を更新します", "workload_id", workload.ID.String(), "status", state.Status, "ready_count", state.ReadyCount, "reasons", len(state.Reasons))
	return step.store.UpdateState(ctx, workload.ID, state, workload.EventOf(state, now))
}
