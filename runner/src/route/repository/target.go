package repository

import (
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/route/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// targetView は、向けられるかの判断に要る、Workload と今の版の列。読むだけ。
type targetView struct {
	Type              string     `gorm:"column:type"`
	DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
	Ports             []byte     `gorm:"column:ports"`
}

// shareLock は、読む行を FOR SHARE でロックする指定を付ける。同じ行を読む他の Route は待たせず、変更と削除だけを待たせる。
func shareLock(tx *gorm.DB) *gorm.DB {
	return tx.Clauses(clause.Locking{Strength: clause.LockingStrengthShare})
}

// checkRouteTarget は、向け先の Workload を FOR SHARE でロックし、Route を受けられるかを確かめる。
// 向け先の削除やデプロイ(Workload を FOR UPDATE でロックする)と同時に走っても、宙に浮いた Route ができない。
// ロックと読み込みを別の文にするのは、ロックを待った後の、今の版のポートを読むため(1つの文だと、待つ前の版のポートを読むことがある)。
func checkRouteTarget(tx *gorm.DB, route model.Route) error {
	record := route.Record()
	var locked struct {
		ID string `gorm:"column:id"`
	}
	err := shareLock(tx.Table("workloads").Select("id")).
		Where("id = ? AND tenant_id = ?", record.WorkloadID.String(), record.TenantID.String()).Take(&locked).Error
	if err != nil {
		return table.MissingAs(err, rule.ErrWorkloadNotFound, "workloads のロック")
	}
	var view targetView
	// 今の版の行は必ずあるので、無ければ、Workload が無いのではなく、データの壊れとして失敗させる
	err = tx.Table("workloads AS w").Select("w.type, w.delete_requested_at, s.ports").
		Joins("JOIN specs AS s ON s.workload_id = w.id AND s.version = w.spec_version").Where("w.id = ?", locked.ID).Take(&view).Error
	if err != nil {
		return fmt.Errorf("向け先の Workload %s の今の版の読み込み: %w", locked.ID, err)
	}
	var ports []sharedmodel.PortRecord
	if len(view.Ports) > 0 {
		if err := json.Unmarshal(view.Ports, &ports); err != nil {
			return fmt.Errorf("specs の ports を読めません: %w", err)
		}
	}
	return model.RouteTarget{Type: sharedmodel.WorkloadType(view.Type), Deleting: view.DeleteRequestedAt != nil, Ports: ports}.Accept(record.Port)
}
