package service

import (
	"context"
	"fmt"

	"github.com/launchs-org/runner/tenant/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// Update は Tenant の name や上限を変える。削除中なら rule.ErrTenantDeleting。
// 反映(ResourceQuota の更新)は reconciler が行う。
func (svc *TenantService) Update(ctx context.Context, id sharedmodel.TenantID, change model.TenantChange) (model.Tenant, error) {
	tenant, err := svc.store.Update(ctx, id, func(tenant *model.Tenant) error {
		return tenant.Apply(change, svc.now())
	})
	if err != nil {
		return model.Tenant{}, fmt.Errorf("Tenant の変更: %w", err)
	}
	return tenant, nil
}

// Delete は Tenant の削除を受け付ける。削除中にもう一度呼んでも、そのまま成功する。
// 実際に消すのは reconciler(namespace の削除)と watcher(消え終わった後の行の削除)。
func (svc *TenantService) Delete(ctx context.Context, id sharedmodel.TenantID) (model.Tenant, error) {
	tenant, err := svc.store.Update(ctx, id, func(tenant *model.Tenant) error {
		tenant.RequestDelete(svc.now())
		return nil
	})
	if err != nil {
		return model.Tenant{}, fmt.Errorf("Tenant の削除の受け付け: %w", err)
	}
	return tenant, nil
}
