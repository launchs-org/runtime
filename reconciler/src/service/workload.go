package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// WorkloadSource は、反映するべき Workload を読む(repository が満たす)。
type WorkloadSource interface {
	// List は、DB にあるすべての long_running の Workload を、今の版の Spec と Tenant の状態つきで返す。
	List(ctx context.Context) ([]model.WorkloadRecord, error)
	// Wanted は、Workload の行がまだあり、Workload も Tenant も削除を受け付けていないかを返す。
	// Deployment を新しく作る直前に、もう一度確かめるために使う。
	Wanted(ctx context.Context, id sharedmodel.WorkloadID) (bool, error)
}

// WorkloadCluster は、Workload を Kubernetes に反映する操作(cluster が満たす)。
type WorkloadCluster interface {
	// ApplyWorkload は、Deployment、ConfigMap、Secret、Service を、workload の姿になるよう作る(違えば置き換える)。
	// 新しく作る直前に stillWanted を呼び、false なら作らない。
	ApplyWorkload(ctx context.Context, workload model.Workload, stillWanted model.CreateGuard) error
	// DeleteWorkload は Workload の Deployment を消す。すでに無ければ何もしない。
	DeleteWorkload(ctx context.Context, ref model.WorkloadRef) error
}

// WorkloadStep は、Workload を反映する仕事(shared/service の Step)。TenantStep の後に動かす。
type WorkloadStep struct {
	source  WorkloadSource
	cluster WorkloadCluster
	open    model.Opener
}

// NewWorkloadStep は WorkloadStep を作る。open は、DB の秘密の値を復号する関数。
func NewWorkloadStep(source WorkloadSource, cluster WorkloadCluster, open model.Opener) *WorkloadStep {
	return &WorkloadStep{source: source, cluster: cluster, open: open}
}

// Name はログと区間に出す、仕事の名前。
func (step *WorkloadStep) Name() string {
	return "workload"
}

// Run は、DB のすべての Workload を Kubernetes に反映する。
// 1つの Workload の失敗(復号の失敗を含む)で、他の Workload の反映を止めない。失敗は集めて返し、次の回でやり直す。
func (step *WorkloadStep) Run(ctx context.Context) error {
	records, err := step.source.List(ctx)
	if err != nil {
		return fmt.Errorf("Workload の一覧の読み込み: %w", err)
	}
	var failures []error
	for _, record := range records {
		if err := step.reconcile(ctx, record); err != nil {
			failures = append(failures, fmt.Errorf("Workload %s の反映: %w", record.ID, err))
		}
	}
	return errors.Join(failures...)
}

// reconcile は1つの Workload を反映する。
// 削除は、秘密の値の復号を要らないので、復号の失敗で消せなくならないよう、復号の前に分ける。
func (step *WorkloadStep) reconcile(ctx context.Context, record model.WorkloadRecord) error {
	switch record.Action() {
	case model.WorkloadDelete:
		return step.cluster.DeleteWorkload(ctx, record.Ref())
	case model.WorkloadApply:
		workload, err := record.Restore(step.open)
		if err != nil {
			return fmt.Errorf("Spec の復元: %w", err)
		}
		return step.cluster.ApplyWorkload(ctx, workload, func(ctx context.Context) (bool, error) {
			return step.source.Wanted(ctx, record.ID)
		})
	default:
		return nil
	}
}
