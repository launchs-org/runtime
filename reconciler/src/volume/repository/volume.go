// Package repository は、Volume について reconciler が DB から読む操作を持つ。書かない(dev-docs/database.md)。
package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/reconciler/volume/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// volumeView は、reconciler が読む volumes の列と Tenant の状態。reconciler は volumes の列を書かない。
type volumeView struct {
	ID                string     `gorm:"column:id"`
	TenantID          string     `gorm:"column:tenant_id"`
	Name              string     `gorm:"column:name"`
	SizeGiB           int        `gorm:"column:size_gib"`
	Shared            bool       `gorm:"column:shared"`
	DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
	TenantStatus      *string    `gorm:"column:tenant_status"`
	TenantDeleting    bool       `gorm:"column:tenant_deleting"`
	Released          bool       `gorm:"column:released"`
}

// releasedSQL は、Volume(v)が、終わったパイプラインの workspace か。
const releasedSQL = "EXISTS (SELECT 1 FROM pipelines p WHERE p.id = v.pipeline_id AND p.finished_at IS NOT NULL)"

// VolumeRepository は、反映するべき Volume を DB から読む。
type VolumeRepository struct {
	db *gorm.DB
}

// NewVolumeRepository は VolumeRepository を作る。
func NewVolumeRepository(db *gorm.DB) *VolumeRepository {
	return &VolumeRepository{db: db}
}

// query は、volumes に Tenant を結合した問い合わせ。
func (repo *VolumeRepository) query(ctx context.Context) *gorm.DB {
	return repo.db.WithContext(ctx).Table("volumes AS v").Joins("JOIN tenants t ON t.id = v.tenant_id")
}

// List は、すべての Volume を作った順に返す。
func (repo *VolumeRepository) List(ctx context.Context) ([]model.Volume, error) {
	var views []volumeView
	err := repo.query(ctx).Select("v.id, v.tenant_id, v.name, v.size_gib, v.shared, v.delete_requested_at, t.status AS tenant_status, " +
		"(t.delete_requested_at IS NOT NULL) AS tenant_deleting, " + releasedSQL + " AS released").Order("v.created_at, v.id").Find(&views).Error
	if err != nil {
		return nil, fmt.Errorf("volumes の読み込み: %w", err)
	}
	volumes := make([]model.Volume, 0, len(views))
	for _, view := range views {
		volumes = append(volumes, model.Volume{
			ID: sharedmodel.VolumeID(view.ID), TenantID: sharedmodel.TenantID(view.TenantID), Name: view.Name,
			SizeGiB: view.SizeGiB, Shared: view.Shared, DeleteRequested: view.DeleteRequestedAt != nil,
			TenantReady:    view.TenantStatus != nil && *view.TenantStatus == sharedmodel.TenantStatusReady,
			TenantDeleting: view.TenantDeleting, Released: view.Released,
		})
	}
	return volumes, nil
}

// Wanted は、Volume の行がまだあり、Volume も Tenant も削除を受け付けておらず、終わったパイプラインの workspace でもないかを返す。
func (repo *VolumeRepository) Wanted(ctx context.Context, id sharedmodel.VolumeID) (bool, error) {
	var count int64
	err := repo.query(ctx).Where("v.id = ? AND v.delete_requested_at IS NULL AND t.delete_requested_at IS NULL AND NOT "+releasedSQL, id.String()).Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("volumes の確認: %w", err)
	}
	return count > 0, nil
}
