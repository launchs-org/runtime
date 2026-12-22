package service

import (
	"context"
	"fmt"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// LogStore は、service が必要とするログの読み出し(repository が満たす)。
type LogStore interface {
	// List は、条件に合う行を、読む向き(query.Backward)の順に返す。
	// query.Limit 件か、message の合計が model.MaxLogPageBytes の早い方で切る(最低 1 件)。
	// 同じ向きにまだ行があれば、2つ目の戻り値が true。
	List(ctx context.Context, query model.LogQuery) ([]model.LogEntry, bool, error)
}

// LogWorkloadReader は、ログを読む前に Workload があるかと、どの Tenant のものかを確かめる操作。
type LogWorkloadReader interface {
	// Get は Workload を読む。無ければ model.ErrWorkloadNotFound。
	Get(ctx context.Context, id sharedmodel.WorkloadID) (model.Workload, error)
}

// LogService はログの一覧の手順を組み立てる。
type LogService struct {
	logs      LogStore
	workloads LogWorkloadReader
	tenants   TenantReader
}

// NewLogService は LogService を作る。
func NewLogService(logs LogStore, workloads LogWorkloadReader, tenants TenantReader) *LogService {
	return &LogService{logs: logs, workloads: workloads, tenants: tenants}
}

// ListByWorkload は、Workload のログを1ページ分返す。
// Workload の行が消えた後は model.ErrWorkloadNotFound(その後は Tenant のログとして読む)。
func (svc *LogService) ListByWorkload(ctx context.Context, id sharedmodel.WorkloadID, input model.LogQueryInput) (model.LogPage, error) {
	// Tenant のログの API だけの絞り込みなので、ここでは使わない
	input.WorkloadID = ""
	query, err := model.NewLogQuery(input)
	if err != nil {
		return model.LogPage{}, err
	}
	workload, err := svc.workloads.Get(ctx, id)
	if err != nil {
		return model.LogPage{}, fmt.Errorf("Workload の取得: %w", err)
	}
	query.TenantID, query.WorkloadID = workload.TenantID(), id
	return svc.list(ctx, query)
}

// ListByTenant は、Tenant のログを1ページ分返す。削除した Workload のログも含む。
// 別の Tenant の Workload を指定しても、Tenant でも絞るので、何も返らない。
func (svc *LogService) ListByTenant(ctx context.Context, id sharedmodel.TenantID, input model.LogQueryInput) (model.LogPage, error) {
	// Instance での絞り込みは、Workload のログの API だけ
	input.Instance = ""
	query, err := model.NewLogQuery(input)
	if err != nil {
		return model.LogPage{}, err
	}
	if _, err := svc.tenants.Get(ctx, id); err != nil {
		return model.LogPage{}, fmt.Errorf("Tenant の取得: %w", err)
	}
	query.TenantID = id
	return svc.list(ctx, query)
}

// list は、条件どおりに読んで、1ページにする。
func (svc *LogService) list(ctx context.Context, query model.LogQuery) (model.LogPage, error) {
	entries, more, err := svc.logs.List(ctx, query)
	if err != nil {
		return model.LogPage{}, fmt.Errorf("ログの読み出し: %w", err)
	}
	return model.NewLogPage(entries, query.Backward, more), nil
}
