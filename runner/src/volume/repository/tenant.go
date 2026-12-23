package repository

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/table"
	sharedmodel "github.com/launchs-org/shared/model"
)

// tenantView は、Volume の判断に要る、Tenant の列。読むだけ。
type tenantView struct {
	ID                string     `gorm:"column:id"`
	QuotaVolumeGiB    int        `gorm:"column:quota_volume_gib"`
	DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
}

// readTenant は、Tenant を読む。無ければ rule.ErrTenantNotFound。
func readTenant(db *gorm.DB, id sharedmodel.TenantID) (tenantView, error) {
	var view tenantView
	if err := db.Table("tenants").Where("id = ?", id.String()).Take(&view).Error; err != nil {
		return tenantView{}, table.MissingAs(err, rule.ErrTenantNotFound, "tenants の読み込み")
	}
	return view, nil
}

// lockTenant は、Tenant を FOR UPDATE でロックして読む。容量の合計を数える間、同じ Tenant の Volume が増えないようにするため。
// ロックの順番は Tenant → Volume(dev-docs/database.md の「同時の要求の扱い」)。
func lockTenant(tx *gorm.DB, id sharedmodel.TenantID) (tenantView, error) {
	return readTenant(tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}), id)
}
