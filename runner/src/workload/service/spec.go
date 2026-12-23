package service

import (
	"context"
	"fmt"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// specListContentBytes は、Spec の一覧の1ページに入れる、env の値と files の中身の合計の上限(8MiB)。
// 1つの Spec は 1MiB までなので、件数の上限(limit)だけでは、応答が数十 MiB になり得る。超える手前で切り、next_cursor で続けさせる。
const specListContentBytes = 8 << 20

// GetSpec は、Spec の1つの版を返す。
func (svc *WorkloadService) GetSpec(ctx context.Context, id sharedmodel.WorkloadID, version int) (model.Spec, error) {
	spec, err := svc.store.GetSpec(ctx, id, version)
	if err != nil {
		return model.Spec{}, fmt.Errorf("Spec の取得: %w", err)
	}
	return spec, nil
}

// ListSpecs は、Spec を版の新しい順に、1ページ分返す。
func (svc *WorkloadService) ListSpecs(ctx context.Context, id sharedmodel.WorkloadID, limit int, cursor string) (model.SpecPage, error) {
	if limit < 1 {
		return model.SpecPage{}, rule.NewInputError("limit", "1 以上にしてください")
	}
	var after *model.SpecCursor
	if cursor != "" {
		decoded, err := model.DecodeSpecCursor(cursor)
		if err != nil {
			return model.SpecPage{}, err
		}
		after = &decoded
	}
	specs, more, err := svc.store.ListSpecs(ctx, id, after, limit, specListContentBytes)
	if err != nil {
		return model.SpecPage{}, fmt.Errorf("Spec の一覧の取得: %w", err)
	}
	page := model.SpecPage{Items: specs}
	if more && len(specs) > 0 {
		page.NextCursor = model.SpecCursor{Version: specs[len(specs)-1].Version()}.Encode()
	}
	return page, nil
}
