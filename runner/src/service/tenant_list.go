package service

import (
	"context"
	"fmt"

	"github.com/launchs-org/runner/model"
)

// List は Tenant を作った順に、1ページ分返す。
// 1件多く読んで、続きがあるかを知る(件数がちょうど limit のときに、空のページを返さないため)。
func (svc *TenantService) List(ctx context.Context, limit int, cursor string) (model.TenantPage, error) {
	var after *model.TenantCursor
	if cursor != "" {
		decoded, err := model.DecodeTenantCursor(cursor)
		if err != nil {
			return model.TenantPage{}, err
		}
		after = &decoded
	}
	tenants, err := svc.store.List(ctx, after, limit+1)
	if err != nil {
		return model.TenantPage{}, fmt.Errorf("Tenant の一覧の取得: %w", err)
	}
	page := model.TenantPage{Items: tenants}
	if len(tenants) > limit {
		page.Items = tenants[:limit]
		page.NextCursor = page.Items[limit-1].Cursor().Encode()
	}
	return page, nil
}
