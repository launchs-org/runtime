package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"time"

	"github.com/launchs-org/reconciler/base/rule"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// JobSource は、job の読み込みと、始めた記録(repository が満たす)。
type JobSource interface {
	// ListJobs は、すべての job の Workload を返す。
	ListJobs(ctx context.Context) ([]model.JobRecord, error)
	// JobWanted は、行がまだあり、削除中でも記録済みでもないかを返す。
	JobWanted(ctx context.Context, id sharedmodel.WorkloadID) (bool, error)
	// MarkJobStarted は、実行を始めることを残す。始めてはいけない(削除中など)なら false。
	MarkJobStarted(ctx context.Context, id sharedmodel.WorkloadID, now time.Time) (bool, error)
}

// JobCluster は、job を Kubernetes に反映する操作(cluster が満たす)。
type JobCluster interface {
	// ApplyJob は、job を実行させる。started なのに Job が無ければ、何もしない。
	ApplyJob(ctx context.Context, workload model.Workload, started bool, open model.Opener, guards model.JobGuards) error
	// DeleteJob は Job を消す。もう無ければ true。
	DeleteJob(ctx context.Context, ref model.WorkloadRef) (bool, error)
}

// JobStep は、job を実行させ、終わったものを片付ける仕事(shared/service の Step)。TenantStep の後に動かす。
type JobStep struct {
	source  JobSource
	cluster JobCluster
	secrets SecretSource
	results *rule.TenantResults
	now     func() time.Time
	// cleaned は、Job がもう無いと確かめた、終わった job。終わった job は PaaS が消すまで残るので、
	// 毎回 Kubernetes に問い合わせないようにする。起動し直すと忘れるが、もう一度確かめるだけ
	cleaned map[sharedmodel.WorkloadID]bool
}

// NewJobStep は JobStep を作る。
func NewJobStep(source JobSource, cluster JobCluster, secrets SecretSource, results *rule.TenantResults, now func() time.Time) *JobStep {
	return &JobStep{source: source, cluster: cluster, secrets: secrets, results: results, now: now, cleaned: map[sharedmodel.WorkloadID]bool{}}
}

// Name はログと区間に出す、仕事の名前。
func (step *JobStep) Name() string {
	return "job"
}

// Run は、すべての job を反映する。1つの失敗で、他を止めない。
func (step *JobStep) Run(ctx context.Context) error {
	records, err := step.source.ListJobs(ctx)
	if err != nil {
		return fmt.Errorf("job の一覧の読み込み: %w", err)
	}
	var failures []error
	for _, record := range records {
		if err := sharedmodel.CachedFirst(ctx, func(ctx context.Context) error { return step.reconcile(ctx, record) }); err != nil {
			failures = append(failures, fmt.Errorf("job %s の反映: %w", record.ID, err))
		}
	}
	step.forgetRemoved(records)
	return errors.Join(failures...)
}

// forgetRemoved は、DB に行がもう無い job を、確かめ済みの記録から除く。
// 除かないと、動いている間に片付けたすべての job の ID が、メモリに残り続けるため。
func (step *JobStep) forgetRemoved(records []model.JobRecord) {
	listed := make(map[sharedmodel.WorkloadID]bool, len(records))
	for _, record := range records {
		listed[record.ID] = true
	}
	maps.DeleteFunc(step.cleaned, func(id sharedmodel.WorkloadID, _ bool) bool { return !listed[id] })
}

// reconcile は1つの job を反映する。
func (step *JobStep) reconcile(ctx context.Context, record model.JobRecord) error {
	switch record.Action(step.now()) {
	case model.JobDelete:
		if step.cleaned[record.ID] {
			return nil
		}
		gone, err := step.cluster.DeleteJob(ctx, record.Ref())
		if gone {
			step.cleaned[record.ID] = true
		}
		return err
	case model.JobRun:
		if step.results.Failed(record.TenantID) {
			slog.WarnContext(ctx, "Tenant の反映が済んでいないので、job を始めません", "tenant_id", record.TenantID.String(), "workload_id", record.ID.String())
			return nil
		}
		workload, err := step.secrets.restore(ctx, record.WorkloadRecord)
		if err != nil {
			return err
		}
		workload.MaxRunSeconds = record.RunSeconds(step.now())
		return step.cluster.ApplyJob(ctx, workload, record.StartedAt != nil, step.secrets.Open, model.JobGuards{
			Wanted: func(ctx context.Context) (bool, error) { return step.source.JobWanted(ctx, record.ID) },
			Start: func(ctx context.Context) (bool, error) {
				if err := sharedmodel.RequireLive(ctx); err != nil {
					return false, err
				}
				return step.source.MarkJobStarted(ctx, record.ID, step.now())
			},
		})
	default:
		return nil
	}
}
