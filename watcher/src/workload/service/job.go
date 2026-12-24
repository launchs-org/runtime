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

// JobStore は、job の読み書き(repository が満たす)。
type JobStore interface {
	ListJobs(ctx context.Context, only ...sharedmodel.WorkloadID) ([]model.Job, error)
	// UpdateJobState は、状態と結果を書き、event があれば、同じトランザクションで履歴に足す。
	UpdateJobState(ctx context.Context, id sharedmodel.WorkloadID, state model.JobState, event *model.WorkloadEvent) error
	// Delete は、消え終わった Workload の行を消す。
	Delete(ctx context.Context, id sharedmodel.WorkloadID) error
}

// JobObserver は、Kubernetes にある job のものの様子を読む(cluster が満たす。読むだけ)。
type JobObserver interface {
	ObserveJob(ctx context.Context, job model.Job) (model.JobObservation, error)
}

// JobStep は、job の状態と結果を DB に書き戻す仕事(shared/service の Step)。
type JobStep struct {
	store    JobStore
	observer JobObserver
	now      func() time.Time
}

// NewJobStep は JobStep を作る。
func NewJobStep(store JobStore, observer JobObserver, now func() time.Time) *JobStep {
	return &JobStep{store: store, observer: observer, now: now}
}

// Name はログと区間に出す、仕事の名前。
func (step *JobStep) Name() string {
	return "job"
}

// Run は、すべての job の状態を確かめて書き戻す。1つの失敗で、他を止めない。
func (step *JobStep) Run(ctx context.Context) error {
	return step.observeAll(ctx)
}

// RunFor は、変わった1つだけを確かめて書き戻す。
func (step *JobStep) RunFor(ctx context.Context, change sharedmodel.Change) error {
	if change.Kind != sharedmodel.ChangeWorkload {
		return nil
	}
	return step.observeAll(ctx, sharedmodel.WorkloadID(change.ID))
}

// observeAll は、only のもの(無ければ全部)を1つずつ確かめる。
func (step *JobStep) observeAll(ctx context.Context, only ...sharedmodel.WorkloadID) error {
	// DB を先に読み、その後で Kubernetes を読む。始めた記録(job_started_at)のある行は、Job ができた後なので、
	// この順なら「始めたのに Job が無い」を取り違えない
	jobs, err := step.store.ListJobs(ctx, only...)
	if err != nil {
		return fmt.Errorf("job の一覧の読み込み: %w", err)
	}
	var failures []error
	for _, job := range jobs {
		if err := sharedmodel.CachedFirst(ctx, func(ctx context.Context) error { return step.observe(ctx, job) }); err != nil {
			failures = append(failures, fmt.Errorf("job %s の確認: %w", job.ID, err))
		}
	}
	return errors.Join(failures...)
}

// observe は1つの job の様子を見て、必要なら DB に書く。
// 削除を受け付けた行は、Job も Instance も無くなってから消す。読めなければ、行は残す。
func (step *JobStep) observe(ctx context.Context, job model.Job) error {
	action := job.Action()
	if action == rule.ActionSkip {
		return nil
	}
	observation, err := step.observer.ObserveJob(ctx, job)
	if err != nil {
		return err
	}
	if action == rule.ActionFinishDelete {
		if observation.Found || len(observation.Instances) > 0 {
			return nil
		}
		if err := sharedmodel.RequireLive(ctx); err != nil {
			return err
		}
		slog.InfoContext(ctx, "消え終わった job の行を削除します", "workload_id", job.ID.String(), "tenant_id", job.TenantID.String())
		return step.store.Delete(ctx, job.ID)
	}
	now := step.now()
	state, known := observation.Judge(job, now)
	if !known || job.Matches(state) {
		return nil
	}
	if err := sharedmodel.RequireLive(ctx); err != nil {
		return err
	}
	slog.InfoContext(ctx, "job の状態を更新します", "workload_id", job.ID.String(), "status", state.Status, "reasons", len(state.Reasons))
	return step.store.UpdateJobState(ctx, job.ID, state, job.EventOf(state, now))
}
