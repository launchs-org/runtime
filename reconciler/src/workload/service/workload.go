// Package service は、Workload(job、鍵、古い版の片付けを含む) を Kubernetes に反映する手順を持つ。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/launchs-org/reconciler/base/rule"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// WorkloadSource は、反映するべき Workload を読む(repository が満たす)。
type WorkloadSource interface {
	// List は、DB にあるすべての long_running の Workload を、今の版の Spec と Tenant の状態つきで返す。
	List(ctx context.Context) ([]model.WorkloadRecord, error)
	// Wanted は、Workload の行がまだあり、Workload も Tenant も削除を受け付けておらず、
	// あるべき状態(generation)が、判断に使った行のままかを返す。
	// Deployment を新しく作る直前と、置き換える直前に、もう一度確かめるために使う。
	Wanted(ctx context.Context, id sharedmodel.WorkloadID, generation int64) (bool, error)
}

// WorkloadCluster は、Workload を Kubernetes に反映する操作(cluster が満たす)。
type WorkloadCluster interface {
	// ApplyWorkload は、Deployment、ConfigMap、Secret、Service を、workload の姿になるよう作る(違えば置き換える)。
	// 新しく作る直前と置き換える直前に stillWanted を呼び、false なら続けない(失敗にはしない)。秘密の値は、ConfigMap と Secret を作る直前に open で復号する。
	ApplyWorkload(ctx context.Context, workload model.Workload, open model.Opener, stillWanted rule.CreateGuard) error
	// DeleteWorkload は Workload の Deployment を消す。すでに無ければ何もしない。
	DeleteWorkload(ctx context.Context, ref model.WorkloadRef) error
}

// WorkloadStep は、Workload を反映する仕事(shared/service の Step)。TenantStep の後に動かす。
type WorkloadStep struct {
	source  WorkloadSource
	cluster WorkloadCluster
	secrets SecretSource
	results *rule.TenantResults
}

// NewWorkloadStep は WorkloadStep を作る。secrets は、秘密の値の復号と、API の鍵の用意。
// results は、同じ回に Tenant の反映が失敗した Tenant を知るためのもの(TenantStep と同じものを渡す)。
func NewWorkloadStep(source WorkloadSource, cluster WorkloadCluster, secrets SecretSource, results *rule.TenantResults) *WorkloadStep {
	return &WorkloadStep{source: source, cluster: cluster, secrets: secrets, results: results}
}

// Name はログと区間に出す、仕事の名前。
func (step *WorkloadStep) Name() string {
	return "workload"
}

// Run は、DB のすべての Workload を Kubernetes に反映する。
// 1つの Workload の失敗で、他の Workload の反映を止めない。失敗は集めて返し、次の回でやり直す。
// 同じ回に Tenant の反映が失敗した Tenant の Workload は、反映しない(削除は行う。通信の制限が無いまま Pod を動かさないため)。
func (step *WorkloadStep) Run(ctx context.Context) error {
	records, err := step.source.List(ctx)
	if err != nil {
		return fmt.Errorf("Workload の一覧の読み込み: %w", err)
	}
	var failures []error
	for _, record := range records {
		// 止めるのは反映だけ。削除は、Tenant の反映の成否に関わらず行う(消す方向は、通信の制限が無くても危険が増えないため)
		if record.Action() == rule.ActionApply && step.results.Failed(record.TenantID) {
			slog.WarnContext(ctx, "Tenant の反映が済んでいないので、Workload を反映しません", "tenant_id", record.TenantID.String(), "workload_id", record.ID.String())
			continue
		}
		if err := sharedmodel.CachedFirst(ctx, func(ctx context.Context) error { return step.reconcile(ctx, record) }); err != nil {
			failures = append(failures, fmt.Errorf("Workload %s の反映: %w", record.ID, err))
		}
	}
	return errors.Join(failures...)
}

// reconcile は1つの Workload を反映する。
// 削除は、秘密の値の復号を要らない。復号は、ConfigMap と Secret を作る直前に cluster が行うので、
// 復号の失敗で、削除や、中身を作らない反映(0 台にするなど)が止まらない。
func (step *WorkloadStep) reconcile(ctx context.Context, record model.WorkloadRecord) error {
	switch record.Action() {
	case rule.ActionDelete:
		return step.cluster.DeleteWorkload(ctx, record.Ref())
	case rule.ActionApply:
		workload, err := step.secrets.restore(ctx, record)
		if err != nil {
			return err
		}
		return step.cluster.ApplyWorkload(ctx, workload, step.secrets.Open, func(ctx context.Context) (bool, error) {
			return step.source.Wanted(ctx, record.ID, record.Generation)
		})
	default:
		return nil
	}
}
