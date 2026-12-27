// Package repository は、runner が使う volumes テーブルの操作を持つ。
package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/volume/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// volumeNameConstraint は、Tenant の中で name を一意にする制約の名前(migrate/migration/00007_volumes.sql)。
const volumeNameConstraint = "volumes_tenant_name_unique"

// volumeRow は、volumes の行のうち、runner が書く列(dev-docs/database.md)。
// watcher の列(status、reason、observed_size_gib)は持たない。
type volumeRow struct {
	ID                string     `gorm:"column:id;primaryKey"`
	TenantID          string     `gorm:"column:tenant_id"`
	Name              string     `gorm:"column:name"`
	SizeGiB           int        `gorm:"column:size_gib"`
	Shared            bool       `gorm:"column:shared"`
	DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
	CreatedAt         time.Time  `gorm:"column:created_at"`
	UpdatedAt         time.Time  `gorm:"column:updated_at"`
}

// TableName は GORM に、この構造体が volumes テーブルの行であることを伝える。
func (volumeRow) TableName() string { return "volumes" }

// volumeView は、API で返すために読む行。書き込みには使わない。
type volumeView struct {
	ID                string     `gorm:"column:id"`
	TenantID          string     `gorm:"column:tenant_id"`
	Name              string     `gorm:"column:name"`
	SizeGiB           int        `gorm:"column:size_gib"`
	Shared            bool       `gorm:"column:shared"`
	DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
	CreatedAt         time.Time  `gorm:"column:created_at"`
	UpdatedAt         time.Time  `gorm:"column:updated_at"`
	Status            *string    `gorm:"column:status"`
	Reason            *string    `gorm:"column:reason"`
	ObservedSizeGiB   *int       `gorm:"column:observed_size_gib"`
	TenantDeleting    bool       `gorm:"column:tenant_deleting"`
	MountedBy         []byte     `gorm:"column:mounted_by"`
	Workspace         bool       `gorm:"column:workspace"`
	Released          bool       `gorm:"column:released"`
}

// VolumeRepository は、runner が使う volumes テーブルの操作。
type VolumeRepository struct {
	db *gorm.DB
}

// NewVolumeRepository は VolumeRepository を作る。
func NewVolumeRepository(db *gorm.DB) *VolumeRepository {
	return &VolumeRepository{db: db}
}

// mountedBySQL は、Volume を使っている(table.MountInUseSQL)Workload の ID の一覧(JSON)。終わった job は数えない。
const mountedBySQL = `(SELECT COALESCE(json_agg(used.id ORDER BY used.id), '[]') FROM (
	SELECT DISTINCT w.id FROM workloads w JOIN spec_mounts m ON ` + table.MountInUseSQL + `
	WHERE w.tenant_id = v.tenant_id AND m.volume_name = v.name AND NOT (w.type = 'job' AND w.finished_at IS NOT NULL)
) AS used) AS mounted_by`

// workspaceSQL は、Volume がパイプラインの workspace かと、そのパイプラインが終わったか。
const workspaceSQL = "(v.pipeline_id IS NOT NULL) AS workspace, " +
	"EXISTS (SELECT 1 FROM pipelines p WHERE p.id = v.pipeline_id AND p.finished_at IS NOT NULL) AS released"

// volumeQuery は、Volume を Tenant の状態つきで読む問い合わせ。
func volumeQuery(db *gorm.DB) *gorm.DB {
	return db.Table("volumes AS v").Select("v.*, (t.delete_requested_at IS NOT NULL) AS tenant_deleting, " + workspaceSQL + ", " + mountedBySQL).
		Joins("JOIN tenants AS t ON t.id = v.tenant_id")
}

// volume は、読んだ行を model の値に戻す。
func (view volumeView) volume() model.Volume {
	// DB が作る JSON なので、読めないことは無い。読めなければ空にする
	mountedBy := []string{}
	_ = json.Unmarshal(view.MountedBy, &mountedBy)
	return model.RestoreVolume(model.VolumeRecord{
		Workspace: view.Workspace, Released: view.Released,
		MountedBy: mountedBy,
		ID:        sharedmodel.VolumeID(view.ID), TenantID: sharedmodel.TenantID(view.TenantID), Name: view.Name,
		SizeGiB: view.SizeGiB, Shared: view.Shared, DeleteRequestedAt: table.UTCPointer(view.DeleteRequestedAt),
		CreatedAt: view.CreatedAt.UTC(), UpdatedAt: view.UpdatedAt.UTC(),
		Status: view.Status, Reason: view.Reason, ObservedSizeGiB: view.ObservedSizeGiB, TenantDeleting: view.TenantDeleting,
	})
}

// newVolumeRow は、model の Volume から、書く行を作る。
func newVolumeRow(volume model.Volume) volumeRow {
	record := volume.Record()
	return volumeRow{
		ID: record.ID.String(), TenantID: record.TenantID.String(), Name: record.Name, SizeGiB: record.SizeGiB, Shared: record.Shared,
		DeleteRequestedAt: record.DeleteRequestedAt, CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
	}
}

// volumeBudget は、Tenant の容量の上限と、except 以外の Volume の合計を読む。Tenant の行をロックした後で呼ぶ。
func volumeBudget(tx *gorm.DB, tenant tenantView, except sharedmodel.VolumeID) (model.VolumeBudget, error) {
	var total int
	err := tx.Table("volumes").Select("COALESCE(SUM(size_gib), 0)").
		Where("tenant_id = ? AND id <> ?", tenant.ID, except.String()).Scan(&total).Error
	if err != nil {
		return model.VolumeBudget{}, fmt.Errorf("volumes の容量の合計: %w", err)
	}
	return model.VolumeBudget{QuotaGiB: tenant.QuotaVolumeGiB, OtherGiB: total}, nil
}

// Create は、Tenant を FOR UPDATE でロックし、容量の合計の上限を確かめて、Volume を保存する。
// ロックするので、同じ Tenant への同時の作成で上限を超えない。
func (repo *VolumeRepository) Create(ctx context.Context, volume model.Volume) error {
	row := newVolumeRow(volume)
	return repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		tenant, err := lockTenant(tx, volume.Record().TenantID)
		if err != nil {
			return err
		}
		if tenant.DeleteRequestedAt != nil {
			return rule.ErrTenantDeleting
		}
		budget, err := volumeBudget(tx, tenant, volume.Record().ID)
		if err != nil {
			return err
		}
		if err := budget.Admit(row.SizeGiB); err != nil {
			return err
		}
		if err := tx.Create(&row).Error; err != nil {
			var pgErr *pgconn.PgError
			if errors.Is(err, gorm.ErrDuplicatedKey) && errors.As(err, &pgErr) && pgErr.ConstraintName == volumeNameConstraint {
				return model.ErrVolumeNameTaken
			}
			return fmt.Errorf("volumes の挿入: %w", err)
		}
		return nil
	})
}

// Get は Volume を読む。無ければ model.ErrVolumeNotFound。
func (repo *VolumeRepository) Get(ctx context.Context, id sharedmodel.VolumeID) (model.Volume, error) {
	var view volumeView
	if err := volumeQuery(repo.db.WithContext(ctx)).Where("v.id = ?", id.String()).Take(&view).Error; err != nil {
		return model.Volume{}, table.MissingAs(err, model.ErrVolumeNotFound, "volumes の読み込み")
	}
	return view.volume(), nil
}

// List は、Tenant の中の Volume を、作った順に cursor の続きから最大 limit 件読む。Tenant が無ければ rule.ErrTenantNotFound。
func (repo *VolumeRepository) List(ctx context.Context, tenantID sharedmodel.TenantID, after *model.VolumeCursor, limit int) ([]model.Volume, error) {
	db := repo.db.WithContext(ctx)
	if _, err := readTenant(db, tenantID); err != nil {
		return nil, err
	}
	query := volumeQuery(db).Where("v.tenant_id = ?", tenantID.String()).Order("v.created_at, v.id").Limit(limit)
	if after != nil {
		query = query.Where("(v.created_at, v.id) > (?, ?)", after.CreatedAt, after.ID.String())
	}
	var views []volumeView
	if err := query.Find(&views).Error; err != nil {
		return nil, fmt.Errorf("volumes の一覧の読み込み: %w", err)
	}
	volumes := make([]model.Volume, 0, len(views))
	for _, view := range views {
		volumes = append(volumes, view.volume())
	}
	return volumes, nil
}

// Update は、Tenant → Volume の順にロックして読み、change を適用して保存する。
// change がエラーを返すか、何も変えなければ、書かない。
func (repo *VolumeRepository) Update(ctx context.Context, id sharedmodel.VolumeID, change func(volume *model.Volume, budget model.VolumeBudget) error) (model.Volume, error) {
	var result model.Volume
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Tenant を先にロックするために、どの Tenant のものかだけを、ロックせずに読む(Tenant は変わらない)
		before, err := repo.lockedRead(tx, id, "")
		if err != nil {
			return err
		}
		tenant, err := lockTenant(tx, before.Record().TenantID)
		if err != nil {
			return err
		}
		volume, err := repo.lockedRead(tx, id, clause.LockingStrengthUpdate)
		if err != nil {
			return err
		}
		budget, err := volumeBudget(tx, tenant, id)
		if err != nil {
			return err
		}
		original := volume.Record().UpdatedAt
		if err := change(&volume, budget); err != nil {
			return err
		}
		result = volume
		if volume.Record().UpdatedAt.Equal(original) {
			return nil
		}
		row := newVolumeRow(volume)
		if err := tx.Model(&row).Select("size_gib", "delete_requested_at", "updated_at").Updates(&row).Error; err != nil {
			return fmt.Errorf("volumes の更新: %w", err)
		}
		return nil
	})
	if err != nil {
		return model.Volume{}, err
	}
	return result, nil
}

// lockedRead は、Volume を読む。strength が空でなければ、Volume の行をロックする。
func (repo *VolumeRepository) lockedRead(tx *gorm.DB, id sharedmodel.VolumeID, strength string) (model.Volume, error) {
	query := volumeQuery(tx)
	if strength != "" {
		query = query.Clauses(clause.Locking{Strength: strength, Table: clause.Table{Name: "v"}})
	}
	var view volumeView
	if err := query.Where("v.id = ?", id.String()).Take(&view).Error; err != nil {
		return model.Volume{}, table.MissingAs(err, model.ErrVolumeNotFound, "volumes の読み込み")
	}
	return view.volume(), nil
}
