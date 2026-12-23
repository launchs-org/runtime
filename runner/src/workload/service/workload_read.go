package service

import (
	"context"
	"fmt"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// Get は Workload を返す。削除中でも返す(状態は deleting になる)。
func (svc *WorkloadService) Get(ctx context.Context, id sharedmodel.WorkloadID) (model.Workload, error) {
	workload, err := svc.store.Get(ctx, id)
	if err != nil {
		return model.Workload{}, fmt.Errorf("Workload の取得: %w", err)
	}
	return workload, nil
}

// List は、Tenant の中の Workload を作った順に、1ページ分返す。Tenant が無ければ rule.ErrTenantNotFound。
// names が nil でなければ、その name の Workload だけにする(Workload の鍵で読める範囲)。
// 1件多く読んで、続きがあるかを知る(件数がちょうど limit のときに、空のページを返さないため)。
func (svc *WorkloadService) List(ctx context.Context, tenantID sharedmodel.TenantID, limit int, cursor string, names []string) (model.WorkloadPage, error) {
	// 範囲の確認は controller が行うが、0 以下で呼ばれると、続きの位置の計算で範囲外を読んで panic するので、ここでも守る
	if limit < 1 {
		return model.WorkloadPage{}, rule.NewInputError("limit", "1 以上にしてください")
	}
	var after *model.WorkloadCursor
	if cursor != "" {
		decoded, err := model.DecodeWorkloadCursor(cursor)
		if err != nil {
			return model.WorkloadPage{}, err
		}
		after = &decoded
	}
	workloads, err := svc.store.List(ctx, tenantID, after, limit+1, names)
	if err != nil {
		return model.WorkloadPage{}, fmt.Errorf("Workload の一覧の取得: %w", err)
	}
	page := model.WorkloadPage{Items: workloads}
	if len(workloads) > limit {
		page.Items = workloads[:limit]
		page.NextCursor = page.Items[limit-1].Cursor().Encode()
	}
	return page, nil
}
