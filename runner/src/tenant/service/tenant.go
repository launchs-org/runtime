// Package service は、Tenant の操作の手順を組み立てる。
package service

import (
	"context"
	"fmt"
	"time"

	"github.com/launchs-org/runner/tenant/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TenantStore は、service が必要とする Tenant の保存の操作(repository が満たす)。
// 使う側に interface を置くので、テストでは手書きの fake に差し替えられる。
type TenantStore interface {
	// Create は Tenant を保存する。
	Create(ctx context.Context, tenant model.Tenant) error
	// Get は Tenant を読む。無ければ rule.ErrTenantNotFound。
	Get(ctx context.Context, id sharedmodel.TenantID) (model.Tenant, error)
	// List は、作った順に、cursor の続きから最大 limit 件を返す。cursor が nil なら先頭から。
	List(ctx context.Context, after *model.TenantCursor, limit int) ([]model.Tenant, error)
	// Update は、1つのトランザクションの中で Tenant の行をロックして読み、change を適用して保存する。
	// 確認と書き込みを分けないので、同時の変更が混ざらない(dev-docs/database.md の「同時の要求の扱い」)。
	// 無ければ rule.ErrTenantNotFound。change がエラーを返したら、何も保存しない。
	Update(ctx context.Context, id sharedmodel.TenantID, change func(tenant *model.Tenant) error) (model.Tenant, error)
}

// TenantService は Tenant の作成、取得、一覧、変更、削除の手順を組み立てる。
type TenantService struct {
	store    TenantStore
	newID    func() (sharedmodel.TenantID, error) // ID の発行(テストで決めた値にできるよう、外から受け取る)
	now      func() time.Time                     // 時計(同上)
	defaults sharedmodel.Quota                    // 上限を省かれたときの既定値(環境変数)
}

// NewTenantService は TenantService を作る。
func NewTenantService(store TenantStore, newID func() (sharedmodel.TenantID, error), now func() time.Time, defaults sharedmodel.Quota) *TenantService {
	return &TenantService{store: store, newID: newID, now: now, defaults: defaults}
}

// Create は Tenant を作る。省かれた上限には既定値を入れて保存する。
// 使える状態にするのは reconciler と watcher なので、ここでは DB に書くだけで、creating の Tenant を返す。
func (svc *TenantService) Create(ctx context.Context, rawName string, quota model.QuotaInput) (model.Tenant, error) {
	name, err := model.NewTenantName(rawName)
	if err != nil {
		return model.Tenant{}, err
	}
	resolved, err := quota.Overlay(svc.defaults)
	if err != nil {
		return model.Tenant{}, err
	}
	id, err := svc.newID()
	if err != nil {
		return model.Tenant{}, fmt.Errorf("Tenant の ID の発行: %w", err)
	}
	tenant := model.NewTenant(id, name, resolved, svc.now())
	if err := svc.store.Create(ctx, tenant); err != nil {
		return model.Tenant{}, fmt.Errorf("Tenant の保存: %w", err)
	}
	return tenant, nil
}

// Get は Tenant を返す。削除中でも返す(状態は deleting になる)。
func (svc *TenantService) Get(ctx context.Context, id sharedmodel.TenantID) (model.Tenant, error) {
	tenant, err := svc.store.Get(ctx, id)
	if err != nil {
		return model.Tenant{}, fmt.Errorf("Tenant の取得: %w", err)
	}
	return tenant, nil
}
