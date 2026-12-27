// Package repository は、Volume について watcher が読み書きする DB の操作を持つ。
package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/launchs-org/watcher/base/table"

	"gorm.io/gorm"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/volume/model"
)

// volumesTable は、操作するテーブルの名前。
const volumesTable = "volumes"

// volumeView は、watcher が読む volumes の列。書き込みには使わない。
type volumeView struct {
	ID                string     `gorm:"column:id"`
	TenantID          string     `gorm:"column:tenant_id"`
	Name              string     `gorm:"column:name"`
	SizeGiB           int        `gorm:"column:size_gib"`
	DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
	Status            *string    `gorm:"column:status"`
	Reason            *string    `gorm:"column:reason"`
	ObservedSizeGiB   *int       `gorm:"column:observed_size_gib"`
	TenantDeleting    bool       `gorm:"column:tenant_deleting"`
	Released          bool       `gorm:"column:released"`
}

// releasedSQL は、Volume が、終わったパイプラインの workspace か。引数は、volumes の行を指す名前。
func releasedSQL(volumes string) string {
	return "EXISTS (SELECT 1 FROM pipelines p WHERE p.id = " + volumes + ".pipeline_id AND p.finished_at IS NOT NULL)"
}

// VolumeRepository は、Volume の状態の読み書き。
type VolumeRepository struct {
	db *gorm.DB
}

// NewVolumeRepository は VolumeRepository を作る。
func NewVolumeRepository(db *gorm.DB) *VolumeRepository {
	return &VolumeRepository{db: db}
}

// List は、すべての Volume を作った順に返す。
// only があれば、その ID のものだけ。
func (repo *VolumeRepository) List(ctx context.Context, only ...sharedmodel.VolumeID) ([]model.Volume, error) {
	var views []volumeView
	err := repo.db.WithContext(ctx).Table(volumesTable + " AS v").
		Select("v.id, v.tenant_id, v.name, v.size_gib, v.delete_requested_at, v.status, v.reason, v.observed_size_gib, " +
			"(t.delete_requested_at IS NOT NULL) AS tenant_deleting, " + releasedSQL("v") + " AS released").
		Joins("JOIN tenants t ON t.id = v.tenant_id").Scopes(table.OnlyIDs("v.id", only)).Order("v.created_at, v.id").Find(&views).Error
	if err != nil {
		return nil, fmt.Errorf("volumes の読み込み: %w", err)
	}
	volumes := make([]model.Volume, 0, len(views))
	for _, view := range views {
		volumes = append(volumes, model.Volume{
			ID: sharedmodel.VolumeID(view.ID), TenantID: sharedmodel.TenantID(view.TenantID), Name: view.Name, SizeGiB: view.SizeGiB,
			DeleteRequested: view.DeleteRequestedAt != nil, TenantDeleting: view.TenantDeleting, Released: view.Released,
			Status: view.Status, Reason: view.Reason, ObservedSizeGiB: view.ObservedSizeGiB,
		})
	}
	return volumes, nil
}

// UpdateState は、判断した状態を1回の更新で書く。runner の列には触れない。
func (repo *VolumeRepository) UpdateState(ctx context.Context, id sharedmodel.VolumeID, state model.VolumeState) error {
	err := repo.db.WithContext(ctx).Table(volumesTable).Where("id = ?", id.String()).Updates(map[string]any{
		"status": state.Status, "reason": state.Reason, "observed_size_gib": state.ObservedSizeGiB,
	}).Error
	if err != nil {
		return fmt.Errorf("volumes の状態の書き込み: %w", err)
	}
	return nil
}

// Delete は、消え終わった Volume の行を消す。削除を受け付けた行と、終わったパイプラインの workspace の行だけを消す。
func (repo *VolumeRepository) Delete(ctx context.Context, id sharedmodel.VolumeID) error {
	err := repo.db.WithContext(ctx).Table(volumesTable).Where("id = ? AND (delete_requested_at IS NOT NULL OR "+releasedSQL(volumesTable)+")", id.String()).Delete(&volumeView{}).Error
	if err != nil {
		return fmt.Errorf("volumes の行の削除: %w", err)
	}
	return nil
}
