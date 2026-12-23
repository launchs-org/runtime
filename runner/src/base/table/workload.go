package table

import (
	"gorm.io/gorm"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// WorkloadTenant は、Workload がどの Tenant のものかを返す。無ければ rule.ErrWorkloadNotFound。
func WorkloadTenant(db *gorm.DB, id sharedmodel.WorkloadID) (sharedmodel.TenantID, error) {
	var view struct {
		TenantID string `gorm:"column:tenant_id"`
	}
	if err := db.Table("workloads").Select("tenant_id").Where("id = ?", id.String()).Take(&view).Error; err != nil {
		return "", MissingAs(err, rule.ErrWorkloadNotFound, "workloads の読み込み")
	}
	return sharedmodel.TenantID(view.TenantID), nil
}
