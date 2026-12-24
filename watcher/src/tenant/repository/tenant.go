// Package repository は、Tenant について watcher が読み書きする DB の操作を持つ。
package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/launchs-org/watcher/base/table"

	"gorm.io/gorm"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/tenant/model"
)

// tenantsTable は、操作するテーブルの名前。
// 行の構造体(TableName を持つ型)を作らないのは、watcher が書く列(status、reason)の更新を、
// 列を指定した Updates だけで行い、他の列に触れる余地を無くすため。
const tenantsTable = "tenants"

// tenantView は、watcher が読む tenants の列。書き込みには使わない。
type tenantView struct {
	ID                string     `gorm:"column:id"`
	DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
	Status            *string    `gorm:"column:status"`
	Reason            *string    `gorm:"column:reason"`
}

// TenantRepository は、Tenant の状態の読み書き。
type TenantRepository struct {
	db *gorm.DB
}

// NewTenantRepository は TenantRepository を作る。
func NewTenantRepository(db *gorm.DB) *TenantRepository {
	return &TenantRepository{db: db}
}

// List は、DB にあるすべての Tenant を作った順に返す。
// only があれば、その ID のものだけ。
func (repo *TenantRepository) List(ctx context.Context, only ...sharedmodel.TenantID) ([]model.Tenant, error) {
	var views []tenantView
	if err := repo.db.WithContext(ctx).Table(tenantsTable).Scopes(table.OnlyIDs("id", only)).Order("created_at, id").Find(&views).Error; err != nil {
		return nil, fmt.Errorf("tenants の読み込み: %w", err)
	}
	tenants := make([]model.Tenant, 0, len(views))
	for _, view := range views {
		tenants = append(tenants, model.Tenant{
			ID: sharedmodel.TenantID(view.ID), DeleteRequested: view.DeleteRequestedAt != nil,
			Status: view.Status, Reason: view.Reason,
		})
	}
	return tenants, nil
}

// UpdateStatus は、状態と理由だけを書く。runner の列(updated_at を含む)には触れない。
func (repo *TenantRepository) UpdateStatus(ctx context.Context, id sharedmodel.TenantID, state model.TenantState) error {
	err := repo.db.WithContext(ctx).Table(tenantsTable).Where("id = ?", id.String()).
		Updates(map[string]any{"status": state.Status, "reason": state.Reason}).Error
	if err != nil {
		return fmt.Errorf("tenants の状態の書き込み: %w", err)
	}
	return nil
}

// Delete は、消え終わった Tenant の行を消す。中の行(Workload など)は、外部キーの CASCADE で一緒に消える。
func (repo *TenantRepository) Delete(ctx context.Context, id sharedmodel.TenantID) error {
	if err := repo.db.WithContext(ctx).Table(tenantsTable).Where("id = ?", id.String()).Delete(&tenantView{}).Error; err != nil {
		return fmt.Errorf("tenants の行の削除: %w", err)
	}
	return nil
}
