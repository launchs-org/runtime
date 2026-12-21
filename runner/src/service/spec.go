package service

import (
	"context"
	"fmt"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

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
		return model.SpecPage{}, model.NewInputError("limit", "1 以上にしてください")
	}
	var after *model.SpecCursor
	if cursor != "" {
		decoded, err := model.DecodeSpecCursor(cursor)
		if err != nil {
			return model.SpecPage{}, err
		}
		after = &decoded
	}
	specs, err := svc.store.ListSpecs(ctx, id, after, limit+1)
	if err != nil {
		return model.SpecPage{}, fmt.Errorf("Spec の一覧の取得: %w", err)
	}
	page := model.SpecPage{Items: specs}
	if len(specs) > limit {
		page.Items = specs[:limit]
		page.NextCursor = model.SpecCursor{Version: page.Items[limit-1].Version()}.Encode()
	}
	return page, nil
}
