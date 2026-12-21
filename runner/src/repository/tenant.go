package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// tenantRow は、tenants の行のうち、runner が書く列(dev-docs/database.md)。
// watcher の列(status、reason)は持たない。持つと、保存のたびに watcher の書いた値を上書きしてしまうため。
type tenantRow struct {
	ID                       string     `gorm:"column:id;primaryKey"`
	Name                     string     `gorm:"column:name"`
	Namespace                string     `gorm:"column:namespace"`
	QuotaCPUMillis           int        `gorm:"column:quota_cpu_millis"`
	QuotaMemoryMiB           int        `gorm:"column:quota_memory_mib"`
	QuotaEphemeralStorageMiB int        `gorm:"column:quota_ephemeral_storage_mib"`
	QuotaVolumeGiB           int        `gorm:"column:quota_volume_gib"`
	QuotaWorkloads           int        `gorm:"column:quota_workloads"`
	DeleteRequestedAt        *time.Time `gorm:"column:delete_requested_at"`
	CreatedAt                time.Time  `gorm:"column:created_at"`
	UpdatedAt                time.Time  `gorm:"column:updated_at"`
}

// TableName は GORM に、この構造体が tenants テーブルの行であることを伝える。
func (tenantRow) TableName() string { return "tenants" }

// tenantView は、API で返すために読む行。watcher が書く status と reason も読む。
// 書き込みには使わない(TableName を持たないので、読むときに Table で指す)。
type tenantView struct {
	ID                       string     `gorm:"column:id"`
	Name                     string     `gorm:"column:name"`
	QuotaCPUMillis           int        `gorm:"column:quota_cpu_millis"`
	QuotaMemoryMiB           int        `gorm:"column:quota_memory_mib"`
	QuotaEphemeralStorageMiB int        `gorm:"column:quota_ephemeral_storage_mib"`
	QuotaVolumeGiB           int        `gorm:"column:quota_volume_gib"`
	QuotaWorkloads           int        `gorm:"column:quota_workloads"`
	DeleteRequestedAt        *time.Time `gorm:"column:delete_requested_at"`
	Status                   *string    `gorm:"column:status"`
	Reason                   *string    `gorm:"column:reason"`
	CreatedAt                time.Time  `gorm:"column:created_at"`
	UpdatedAt                time.Time  `gorm:"column:updated_at"`
}

// tenantsTable は、読むときに指すテーブルの名前。
const tenantsTable = "tenants"

// record は、読んだ行を model の値に戻す。
func (view tenantView) record() model.TenantRecord {
	return model.TenantRecord{
		ID:   sharedmodel.TenantID(view.ID),
		Name: view.Name,
		Quota: sharedmodel.Quota{
			CPUMillis: view.QuotaCPUMillis, MemoryMiB: view.QuotaMemoryMiB, EphemeralStorageMiB: view.QuotaEphemeralStorageMiB,
			VolumeGiB: view.QuotaVolumeGiB, Workloads: view.QuotaWorkloads,
		},
		DeleteRequestedAt: utcPointer(view.DeleteRequestedAt),
		Status:            view.Status, Reason: view.Reason,
		CreatedAt: view.CreatedAt.UTC(), UpdatedAt: view.UpdatedAt.UTC(),
	}
}

// utcPointer は、時刻の指す先を UTC にそろえる。
func utcPointer(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	utc := value.UTC()
	return &utc
}

// newTenantRow は、model の Tenant から、書く行を作る。
func newTenantRow(tenant model.Tenant) tenantRow {
	record := tenant.Record()
	return tenantRow{
		ID: record.ID.String(), Name: record.Name, Namespace: record.ID.Namespace(),
		QuotaCPUMillis: record.Quota.CPUMillis, QuotaMemoryMiB: record.Quota.MemoryMiB,
		QuotaEphemeralStorageMiB: record.Quota.EphemeralStorageMiB, QuotaVolumeGiB: record.Quota.VolumeGiB,
		QuotaWorkloads: record.Quota.Workloads, DeleteRequestedAt: record.DeleteRequestedAt,
		CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
	}
}

// TenantRepository は、runner が使う tenants テーブルの操作。
type TenantRepository struct {
	db *gorm.DB
}

// NewTenantRepository は TenantRepository を作る。
func NewTenantRepository(db *gorm.DB) *TenantRepository {
	return &TenantRepository{db: db}
}

// Create は Tenant を保存する。status と reason は書かず、NULL のままにする(watcher の列)。
func (repo *TenantRepository) Create(ctx context.Context, tenant model.Tenant) error {
	row := newTenantRow(tenant)
	if err := repo.db.WithContext(ctx).Create(&row).Error; err != nil {
		return fmt.Errorf("tenants の挿入: %w", err)
	}
	return nil
}

// Get は Tenant を読む。無ければ model.ErrTenantNotFound。
func (repo *TenantRepository) Get(ctx context.Context, id sharedmodel.TenantID) (model.Tenant, error) {
	return readTenant(repo.db.WithContext(ctx), id)
}

// readTenant は1行を読む。db にトランザクションを渡せば、その中で読む。
func readTenant(db *gorm.DB, id sharedmodel.TenantID) (model.Tenant, error) {
	var view tenantView
	err := db.Table(tenantsTable).Where("id = ?", id.String()).Take(&view).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Tenant{}, model.ErrTenantNotFound
	}
	if err != nil {
		return model.Tenant{}, fmt.Errorf("tenants の読み込み: %w", err)
	}
	return model.RestoreTenant(view.record()), nil
}

// List は、作った順(created_at、id)に、cursor の続きから最大 limit 件を読む。
// created_at が同じ行があっても、id で順番が決まるので、抜けも重複も起きない。
func (repo *TenantRepository) List(ctx context.Context, after *model.TenantCursor, limit int) ([]model.Tenant, error) {
	query := repo.db.WithContext(ctx).Table(tenantsTable).Order("created_at, id").Limit(limit)
	if after != nil {
		query = query.Where("(created_at, id) > (?, ?)", after.CreatedAt, after.ID.String())
	}
	var views []tenantView
	if err := query.Find(&views).Error; err != nil {
		return nil, fmt.Errorf("tenants の一覧の読み込み: %w", err)
	}
	tenants := make([]model.Tenant, 0, len(views))
	for _, view := range views {
		tenants = append(tenants, model.RestoreTenant(view.record()))
	}
	return tenants, nil
}

// Update は、1つのトランザクションの中で、行を FOR UPDATE でロックして読み、change を適用して保存する。
// 書くのは runner の列だけ(Select で列を指す)。status と reason には触れない。
func (repo *TenantRepository) Update(ctx context.Context, id sharedmodel.TenantID, change func(tenant *model.Tenant) error) (model.Tenant, error) {
	var updated model.Tenant
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var view tenantView
		err := tx.Table(tenantsTable).Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
			Where("id = ?", id.String()).Take(&view).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.ErrTenantNotFound
		}
		if err != nil {
			return fmt.Errorf("tenants のロック: %w", err)
		}
		tenant := model.RestoreTenant(view.record())
		if err := change(&tenant); err != nil {
			return err
		}
		row := newTenantRow(tenant)
		columns := []string{"name", "quota_cpu_millis", "quota_memory_mib", "quota_ephemeral_storage_mib", "quota_volume_gib", "quota_workloads", "delete_requested_at", "updated_at"}
		if err := tx.Model(&tenantRow{}).Where("id = ?", row.ID).Select(columns).Updates(&row).Error; err != nil {
			return fmt.Errorf("tenants の更新: %w", err)
		}
		updated = tenant
		return nil
	})
	if err != nil {
		return model.Tenant{}, err
	}
	// 保存した後の行(watcher の列を含む)を返す
	return updated, nil
}
