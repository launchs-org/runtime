package repository

import (
	"context"
	"fmt"
	"reflect"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// Update は、Tenant → Route → 向け先の Workload の順にロックして読み、change を適用して保存する。
// change がエラーを返すか、何も変えなければ、書かない。
func (repo *RouteRepository) Update(ctx context.Context, id sharedmodel.RouteID, change func(route *model.Route) error) (model.Route, error) {
	var result model.Route
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Tenant を先にロックするために、どの Tenant のものかだけを、ロックせずに読む(Tenant は変わらない)
		owner, err := readRoute(tx, id)
		if err != nil {
			return err
		}
		if _, err := lockTenant(tx, owner.Record().TenantID, clause.LockingStrengthShare); err != nil {
			return err
		}
		route, err := readRoute(tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate, Table: clause.Table{Name: "r"}}), id)
		if err != nil {
			return err
		}
		original, before := route.Record(), newRouteRow(route)
		if err := change(&route); err != nil {
			return err
		}
		result = route
		// 時刻ではなく中身で比べる(時計のずれで時刻が同じになっても、受け付けた変更を書き落とさないため)
		row := newRouteRow(route)
		if reflect.DeepEqual(before, row) {
			return nil
		}
		// 世代が進むのは、向け先が変わったときだけ(削除の受け付けでは、向け先を確かめない)
		if route.Record().Generation != original.Generation {
			if err := checkRouteTarget(tx, route); err != nil {
				return err
			}
		}
		if err := tx.Model(&row).Select("workload_id", "port", "generation", "delete_requested_at", "updated_at").Updates(&row).Error; err != nil {
			return fmt.Errorf("routes の更新: %w", err)
		}
		return nil
	})
	if err != nil {
		return model.Route{}, err
	}
	return result, nil
}

// readRoute は1行を読む。db にロックの指定を付ければ、行をロックする。
func readRoute(db *gorm.DB, id sharedmodel.RouteID) (model.Route, error) {
	var view routeView
	if err := routeQuery(db).Where("r.id = ?", id.String()).Take(&view).Error; err != nil {
		return model.Route{}, table.MissingAs(err, model.ErrRouteNotFound, "routes の読み込み")
	}
	return view.route(), nil
}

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
