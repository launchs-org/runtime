package table

import (
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TenantDeleting は、Tenant が削除中かを返す。無ければ rule.ErrTenantNotFound。
// db にロックの指定を付ければ、行をロックする(ロックの順番は、Tenant が最初。dev-docs/database.md の「同時の要求の扱い」)。
func TenantDeleting(db *gorm.DB, id sharedmodel.TenantID) (bool, error) {
	var view struct {
		ID                string     `gorm:"column:id"`
		DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
	}
	if err := db.Table("tenants").Select("id", "delete_requested_at").Where("id = ?", id.String()).Take(&view).Error; err != nil {
		return false, MissingAs(err, rule.ErrTenantNotFound, "tenants の読み込み")
	}
	return view.DeleteRequestedAt != nil, nil
}
