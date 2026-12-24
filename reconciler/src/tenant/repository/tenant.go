// Package repository は、Tenant について reconciler が DB から読む操作を持つ。書かない(dev-docs/database.md)。
package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/reconciler/tenant/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// tenantView は、reconciler が読む tenants の列。書き込みには使わない
// (TableName を持たないので、読むときに Table で指す。reconciler は tenants の列を書かないため)。
type tenantView struct {
	ID                       string     `gorm:"column:id"`
	QuotaCPUMillis           int        `gorm:"column:quota_cpu_millis"`
	QuotaMemoryMiB           int        `gorm:"column:quota_memory_mib"`
	QuotaEphemeralStorageMiB int        `gorm:"column:quota_ephemeral_storage_mib"`
	QuotaVolumeGiB           int        `gorm:"column:quota_volume_gib"`
	QuotaWorkloads           int        `gorm:"column:quota_workloads"`
	DeleteRequestedAt        *time.Time `gorm:"column:delete_requested_at"`
}

// TenantRepository は、反映するべき Tenant を DB から読む。
type TenantRepository struct {
	db *gorm.DB
}

// NewTenantRepository は TenantRepository を作る。
func NewTenantRepository(db *gorm.DB) *TenantRepository {
	return &TenantRepository{db: db}
}

// List は、DB にあるすべての Tenant を、作った順に返す。
func (repo *TenantRepository) List(ctx context.Context) ([]model.Tenant, error) {
	var views []tenantView
	if err := repo.db.WithContext(ctx).Table("tenants").Order("created_at, id").Find(&views).Error; err != nil {
		return nil, fmt.Errorf("tenants の読み込み: %w", err)
	}
	tenants := make([]model.Tenant, 0, len(views))
	for _, view := range views {
		tenants = append(tenants, model.Tenant{
			ID: sharedmodel.TenantID(view.ID),
			Quota: sharedmodel.Quota{
				CPUMillis: view.QuotaCPUMillis, MemoryMiB: view.QuotaMemoryMiB, EphemeralStorageMiB: view.QuotaEphemeralStorageMiB,
				VolumeGiB: view.QuotaVolumeGiB, Workloads: view.QuotaWorkloads,
			},
			DeleteRequested: view.DeleteRequestedAt != nil,
		})
	}
	return tenants, nil
}
