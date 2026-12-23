package service

import (
	"context"
	"fmt"
	"time"

	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// InstanceReader は、Kubernetes から Instance を読む操作(cluster が満たす)。
type InstanceReader interface {
	// List は、Workload の Pod を Instance にして返す。Kubernetes に問い合わせられなければ model.ErrClusterUnavailable。
	List(ctx context.Context, tenantID sharedmodel.TenantID, workloadID sharedmodel.WorkloadID) ([]model.Instance, error)
}

// InstanceService は Instance の一覧の手順を組み立てる。Instance は DB に持たず、Kubernetes から読む。
type InstanceService struct {
	workloads WorkloadFinder
	instances InstanceReader
	timeout   time.Duration // Kubernetes への問い合わせの待ち時間の上限
}

// WorkloadFinder は、Instance を読む前に Workload があるかを確かめる操作(WorkloadStore の一部)。
type WorkloadFinder interface {
	// Get は Workload を読む。無ければ rule.ErrWorkloadNotFound。
	Get(ctx context.Context, id sharedmodel.WorkloadID) (model.Workload, error)
}

// NewInstanceService は InstanceService を作る。
// timeout は Kubernetes への問い合わせを待つ上限。応答しない API サーバーに、要求が詰まらないようにするため。
func NewInstanceService(workloads WorkloadFinder, instances InstanceReader, timeout time.Duration) *InstanceService {
	return &InstanceService{workloads: workloads, instances: instances, timeout: timeout}
}

// List は、Workload の Instance を返す。Workload が無ければ rule.ErrWorkloadNotFound。
// 削除中の Workload でも読める(消え終わるまでの Pod が見える)。
func (svc *InstanceService) List(ctx context.Context, id sharedmodel.WorkloadID) ([]model.Instance, error) {
	workload, err := svc.workloads.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("Workload の取得: %w", err)
	}
	queryCtx, cancel := context.WithTimeout(ctx, svc.timeout)
	defer cancel()
	instances, err := svc.instances.List(queryCtx, workload.TenantID(), workload.ID())
	if err != nil {
		return nil, fmt.Errorf("Instance の一覧の取得: %w", err)
	}
	return instances, nil
}
