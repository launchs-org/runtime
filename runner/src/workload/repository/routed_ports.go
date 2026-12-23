package repository

import (
	"fmt"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// routedPorts は、Workload に向いている Route が使っているポートの name を返す。Workload をロックした後に呼ぶ。
// 削除を受け付けた Route は、もう通信が要らないので数えない。
func routedPorts(tx *gorm.DB, id sharedmodel.WorkloadID) ([]string, error) {
	var ports []string
	err := tx.Table("routes").Select("DISTINCT port").Where("workload_id = ? AND delete_requested_at IS NULL", id.String()).Find(&ports).Error
	if err != nil {
		return nil, fmt.Errorf("routes の確認: %w", err)
	}
	return ports, nil
}

// checkRoutedPorts は、これから動かす版の ports に、Route が使っているポートがあるかを確かめる。
func checkRoutedPorts(tx *gorm.DB, id sharedmodel.WorkloadID, ports []model.PortRecord) error {
	routed, err := routedPorts(tx, id)
	if err != nil {
		return err
	}
	return model.CheckRoutedPorts(routed, ports)
}

// checkDelete は、削除を新しく受け付けるときに、向いている Route が無いかを確かめる。
// Tenant が削除中なら、Route も一緒に消えるので断らない。
func checkDelete(tx *gorm.DB, before, after model.Workload) error {
	if before.Record().DeleteRequestedAt != nil || after.Record().DeleteRequestedAt == nil || before.Record().TenantDeleting {
		return nil
	}
	routed, err := routedPorts(tx, after.ID())
	if err != nil {
		return err
	}
	if len(routed) > 0 {
		return model.ErrRouteTargetsWorkload
	}
	return nil
}
