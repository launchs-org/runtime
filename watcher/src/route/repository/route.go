// Package repository は、Route について watcher が読み書きする DB の操作を持つ。
package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/launchs-org/watcher/base/table"

	"gorm.io/gorm"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/route/model"
)

// routesTable は、操作するテーブルの名前。
const routesTable = "routes"

// routeView は、watcher が読む routes の列。書き込みには使わない。
type routeView struct {
	ID                 string     `gorm:"column:id"`
	TenantID           string     `gorm:"column:tenant_id"`
	Generation         int64      `gorm:"column:generation"`
	DeleteRequestedAt  *time.Time `gorm:"column:delete_requested_at"`
	Status             *string    `gorm:"column:status"`
	Reason             *string    `gorm:"column:reason"`
	ObservedGeneration *int64     `gorm:"column:observed_generation"`
	TenantDeleting     bool       `gorm:"column:tenant_deleting"`
}

// RouteRepository は、Route の状態の読み書き。
type RouteRepository struct {
	db *gorm.DB
}

// NewRouteRepository は RouteRepository を作る。
func NewRouteRepository(db *gorm.DB) *RouteRepository {
	return &RouteRepository{db: db}
}

// List は、すべての Route を作った順に返す。
// only があれば、その ID のものだけ。
func (repo *RouteRepository) List(ctx context.Context, only ...sharedmodel.RouteID) ([]model.Route, error) {
	var views []routeView
	err := repo.db.WithContext(ctx).Table(routesTable + " AS r").
		Select("r.id, r.tenant_id, r.generation, r.delete_requested_at, r.status, r.reason, r.observed_generation, " +
			"(t.delete_requested_at IS NOT NULL) AS tenant_deleting").
		Joins("JOIN tenants t ON t.id = r.tenant_id").Scopes(table.OnlyIDs("r.id", only)).Order("r.created_at, r.id").Find(&views).Error
	if err != nil {
		return nil, fmt.Errorf("routes の読み込み: %w", err)
	}
	routes := make([]model.Route, 0, len(views))
	for _, view := range views {
		routes = append(routes, model.Route{
			ID: sharedmodel.RouteID(view.ID), TenantID: sharedmodel.TenantID(view.TenantID), Generation: view.Generation,
			DeleteRequested: view.DeleteRequestedAt != nil, TenantDeleting: view.TenantDeleting,
			Status: view.Status, Reason: view.Reason, ObservedGeneration: view.ObservedGeneration,
		})
	}
	return routes, nil
}

// UpdateState は、判断した状態を1回の更新で書く。runner の列には触れない。
// すでにもっと新しい generation の判断が書かれていれば書かない(リーダーが重なったとき、古い判断で上書きしないため)。
func (repo *RouteRepository) UpdateState(ctx context.Context, id sharedmodel.RouteID, state model.RouteState) error {
	err := repo.db.WithContext(ctx).Table(routesTable).
		Where("id = ? AND (observed_generation IS NULL OR observed_generation <= ?)", id.String(), state.ObservedGeneration).
		Updates(map[string]any{"status": state.Status, "reason": state.Reason, "observed_generation": state.ObservedGeneration}).Error
	if err != nil {
		return fmt.Errorf("routes の状態の書き込み: %w", err)
	}
	return nil
}

// Delete は、消え終わった Route の行を消す。削除を受け付けた行だけを消す。
func (repo *RouteRepository) Delete(ctx context.Context, id sharedmodel.RouteID) error {
	err := repo.db.WithContext(ctx).Table(routesTable).Where("id = ? AND delete_requested_at IS NOT NULL", id.String()).Delete(&routeView{}).Error
	if err != nil {
		return fmt.Errorf("routes の行の削除: %w", err)
	}
	return nil
}
