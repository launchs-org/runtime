package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// routeView は、reconciler が読む routes の列と、Tenant の状態、向け先の Workload のポート。reconciler は routes の列を書かない。
type routeView struct {
	ID                string     `gorm:"column:id"`
	TenantID          string     `gorm:"column:tenant_id"`
	Host              string     `gorm:"column:host"`
	Path              string     `gorm:"column:path"`
	Port              string     `gorm:"column:port"`
	Generation        int64      `gorm:"column:generation"`
	DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
	TenantStatus      *string    `gorm:"column:tenant_status"`
	TenantDeleting    bool       `gorm:"column:tenant_deleting"`
	WorkloadName      string     `gorm:"column:workload_name"`
	CurrentPorts      []byte     `gorm:"column:current_ports"`
	SettledPorts      []byte     `gorm:"column:settled_ports"`
}

// routeColumns は、routeView に読む列。
const routeColumns = "r.id, r.tenant_id, r.host, r.path, r.port, r.generation, r.delete_requested_at, t.status AS tenant_status, " +
	"(t.delete_requested_at IS NOT NULL) AS tenant_deleting, w.name AS workload_name, cur.ports AS current_ports, settled.ports AS settled_ports"

// RouteRepository は、反映するべき Route を DB から読む。
type RouteRepository struct {
	db *gorm.DB
}

// NewRouteRepository は RouteRepository を作る。
func NewRouteRepository(db *gorm.DB) *RouteRepository {
	return &RouteRepository{db: db}
}

// query は、routes に Tenant を結合した問い合わせ。
func (repo *RouteRepository) query(ctx context.Context) *gorm.DB {
	return repo.db.WithContext(ctx).Table("routes AS r").Joins("JOIN tenants t ON t.id = r.tenant_id")
}

// List は、すべての Route を、向け先の今の版と反映し終わった版のポートと一緒に、作った順に返す。
func (repo *RouteRepository) List(ctx context.Context) ([]model.Route, error) {
	var views []routeView
	err := repo.query(ctx).Select(routeColumns).
		Joins("JOIN workloads w ON w.id = r.workload_id").
		Joins("LEFT JOIN specs cur ON cur.workload_id = w.id AND cur.version = w.spec_version").
		Joins("LEFT JOIN specs settled ON settled.workload_id = w.id AND settled.version = w.observed_spec_version").
		Order("r.created_at, r.id").Find(&views).Error
	if err != nil {
		return nil, fmt.Errorf("routes の読み込み: %w", err)
	}
	routes := make([]model.Route, 0, len(views))
	for _, view := range views {
		routes = append(routes, model.Route{
			ID: sharedmodel.RouteID(view.ID), TenantID: sharedmodel.TenantID(view.TenantID),
			Host: view.Host, Path: view.Path, Port: view.Port, Generation: view.Generation, WorkloadName: view.WorkloadName,
			CurrentPorts: decodePorts(ctx, view.CurrentPorts), SettledPorts: decodePorts(ctx, view.SettledPorts),
			DeleteRequested: view.DeleteRequestedAt != nil,
			TenantReady:     view.TenantStatus != nil && *view.TenantStatus == sharedmodel.TenantStatusReady,
			TenantDeleting:  view.TenantDeleting,
		})
	}
	return routes, nil
}

// decodePorts は、specs の ports を読む。読めなければ警告を出して空にする
// (一覧の全体を失敗にせず、その Route の反映だけを ErrRoutePortMissing で失敗にするため)。
func decodePorts(ctx context.Context, raw []byte) []sharedmodel.PortRecord {
	if len(raw) == 0 {
		return nil
	}
	var ports []sharedmodel.PortRecord
	if err := json.Unmarshal(raw, &ports); err != nil {
		slog.WarnContext(ctx, "specs の ports を読めません", "error", err)
		return nil
	}
	return ports
}

// Wanted は、Route の行がまだあり、Route も Tenant も削除を受け付けていないかを返す。
func (repo *RouteRepository) Wanted(ctx context.Context, id sharedmodel.RouteID) (bool, error) {
	var count int64
	err := repo.query(ctx).Where("r.id = ? AND r.delete_requested_at IS NULL AND t.delete_requested_at IS NULL", id.String()).Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("routes の確認: %w", err)
	}
	return count > 0, nil
}
