package repository

import (
	"context"
	"fmt"
	"reflect"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/route/model"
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
		if _, err := table.TenantDeleting(shareLock(tx), owner.Record().TenantID); err != nil {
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
