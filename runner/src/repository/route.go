package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// routes の制約の名前(migrate/migration/00009_routes.sql)。
const (
	routeHostPathConstraint   = "routes_host_path_unique"
	routeHostTenantConstraint = "routes_host_tenant_exclusive"
)

// routeRow は、routes の行のうち、runner が書く列(dev-docs/database.md)。
// watcher の列(status、reason、observed_generation)は持たない。
type routeRow struct {
	ID                string     `gorm:"column:id;primaryKey"`
	TenantID          string     `gorm:"column:tenant_id"`
	Host              string     `gorm:"column:host"`
	Path              string     `gorm:"column:path"`
	WorkloadID        string     `gorm:"column:workload_id"`
	Port              string     `gorm:"column:port"`
	Generation        int64      `gorm:"column:generation"`
	DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
	CreatedAt         time.Time  `gorm:"column:created_at"`
	UpdatedAt         time.Time  `gorm:"column:updated_at"`
}

// TableName は GORM に、この構造体が routes テーブルの行であることを伝える。
func (routeRow) TableName() string { return "routes" }

// routeView は、API で返すために読む行。書き込みには使わない。
type routeView struct {
	ID                 string     `gorm:"column:id"`
	TenantID           string     `gorm:"column:tenant_id"`
	Host               string     `gorm:"column:host"`
	Path               string     `gorm:"column:path"`
	WorkloadID         string     `gorm:"column:workload_id"`
	Port               string     `gorm:"column:port"`
	Generation         int64      `gorm:"column:generation"`
	DeleteRequestedAt  *time.Time `gorm:"column:delete_requested_at"`
	CreatedAt          time.Time  `gorm:"column:created_at"`
	UpdatedAt          time.Time  `gorm:"column:updated_at"`
	Status             *string    `gorm:"column:status"`
	Reason             *string    `gorm:"column:reason"`
	ObservedGeneration *int64     `gorm:"column:observed_generation"`
	TenantDeleting     bool       `gorm:"column:tenant_deleting"`
}

// route は、読んだ行を model の値に戻す。
func (view routeView) route() model.Route {
	return model.RestoreRoute(model.RouteRecord{
		ID: sharedmodel.RouteID(view.ID), TenantID: sharedmodel.TenantID(view.TenantID), Host: view.Host, Path: view.Path,
		WorkloadID: sharedmodel.WorkloadID(view.WorkloadID), Port: view.Port, Generation: view.Generation,
		DeleteRequestedAt: table.UTCPointer(view.DeleteRequestedAt), CreatedAt: view.CreatedAt.UTC(), UpdatedAt: view.UpdatedAt.UTC(),
		Status: view.Status, Reason: view.Reason, ObservedGeneration: view.ObservedGeneration, TenantDeleting: view.TenantDeleting,
	})
}

// newRouteRow は、model の Route から、書く行を作る。
func newRouteRow(route model.Route) routeRow {
	record := route.Record()
	return routeRow{
		ID: record.ID.String(), TenantID: record.TenantID.String(), Host: record.Host, Path: record.Path,
		WorkloadID: record.WorkloadID.String(), Port: record.Port, Generation: record.Generation,
		DeleteRequestedAt: record.DeleteRequestedAt, CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
	}
}

// RouteRepository は、runner が使う routes テーブルの操作。
type RouteRepository struct {
	db *gorm.DB
}

// NewRouteRepository は RouteRepository を作る。
func NewRouteRepository(db *gorm.DB) *RouteRepository {
	return &RouteRepository{db: db}
}

// routeQuery は、Route を Tenant の状態つきで読む問い合わせ。
func routeQuery(db *gorm.DB) *gorm.DB {
	return db.Table("routes AS r").Select("r.*, (t.delete_requested_at IS NOT NULL) AS tenant_deleting").
		Joins("JOIN tenants AS t ON t.id = r.tenant_id")
}

// Create は、Tenant と向け先の Workload をロックして確かめ、Route を保存する。
func (repo *RouteRepository) Create(ctx context.Context, route model.Route) error {
	row := newRouteRow(route)
	return repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		tenant, err := lockTenant(tx, route.Record().TenantID, clause.LockingStrengthShare)
		if err != nil {
			return err
		}
		if err := tenant.CheckAcceptsWorkloads(); err != nil {
			return err
		}
		if err := checkRouteTarget(tx, route); err != nil {
			return err
		}
		if err := claimHost(tx, row); err != nil {
			return err
		}
		if err := tx.Create(&row).Error; err != nil {
			return routeInsertError(err)
		}
		return nil
	})
}

// claimHost は、同じ host の作成を順番にし、他の Tenant が使っていないかを確かめる。
// 排他制約だけだと、2つの挿入が互いを待って、デッドロックになることがある。また、path まで同じだと、
// 一意の制約が先に当たり、「他の Tenant が使っている」と返せない。制約は、安全網として残す。
func claimHost(tx *gorm.DB, row routeRow) error {
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "route-host:"+row.Host).Error; err != nil {
		return fmt.Errorf("host のロック: %w", err)
	}
	var others int64
	if err := tx.Table("routes").Where("host = ? AND tenant_id <> ?", row.Host, row.TenantID).Count(&others).Error; err != nil {
		return fmt.Errorf("host の確認: %w", err)
	}
	if others > 0 {
		return model.ErrHostTaken
	}
	return nil
}

// routeInsertError は、挿入の失敗を、破った制約から、host か path の重なりのエラーにする。
func routeInsertError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.ConstraintName {
		case routeHostTenantConstraint:
			return model.ErrHostTaken
		case routeHostPathConstraint:
			return model.ErrRouteConflict
		}
	}
	return fmt.Errorf("routes の挿入: %w", err)
}

// checkRouteTarget は、向け先の Workload を FOR SHARE でロックし、Route を受けられるかを確かめる。
// 向け先の削除やデプロイ(Workload を FOR UPDATE でロックする)と同時に走っても、宙に浮いた Route ができない。
// ロックと読み込みを別の文にするのは、lockWorkload と同じ理由(ロックを待った後の、今の版のポートを読むため)。
func checkRouteTarget(tx *gorm.DB, route model.Route) error {
	record := route.Record()
	var locked struct {
		ID string `gorm:"column:id"`
	}
	err := tx.Table("workloads").Select("id").Clauses(clause.Locking{Strength: clause.LockingStrengthShare}).
		Where("id = ? AND tenant_id = ?", record.WorkloadID.String(), record.TenantID.String()).Take(&locked).Error
	if err != nil {
		return table.MissingAs(err, model.ErrWorkloadNotFound, "workloads のロック")
	}
	var view workloadView
	err = workloadQuery(tx).Where("w.id = ?", locked.ID).Take(&view).Error
	workload, err := restoreWorkload(view, err)
	if err != nil {
		return err
	}
	spec, err := readSpecRecord(tx, workload.ID(), workload.SpecVersion())
	if err != nil {
		return err
	}
	if spec == nil {
		return specRowMissing(tx.Statement.Context, workload.ID(), workload.SpecVersion())
	}
	return model.RouteTarget{Type: workload.Type(), Deleting: workload.Record().DeleteRequestedAt != nil, Ports: spec.Ports}.Accept(record.Port)
}

// Get は Route を読む。無ければ model.ErrRouteNotFound。
func (repo *RouteRepository) Get(ctx context.Context, id sharedmodel.RouteID) (model.Route, error) {
	var view routeView
	if err := routeQuery(repo.db.WithContext(ctx)).Where("r.id = ?", id.String()).Take(&view).Error; err != nil {
		return model.Route{}, table.MissingAs(err, model.ErrRouteNotFound, "routes の読み込み")
	}
	return view.route(), nil
}

// List は、条件に合う Route を、作った順に cursor の続きから最大 Limit 件読む。Tenant が無ければ rule.ErrTenantNotFound。
func (repo *RouteRepository) List(ctx context.Context, query model.RouteQuery) ([]model.Route, error) {
	db := repo.db.WithContext(ctx)
	if _, err := readTenant(db, query.TenantID); err != nil {
		return nil, err
	}
	find := routeQuery(db).Where("r.tenant_id = ?", query.TenantID.String()).Order("r.created_at, r.id").Limit(query.Limit)
	if query.WorkloadID != "" {
		find = find.Where("r.workload_id = ?", query.WorkloadID.String())
	}
	if query.After != nil {
		find = find.Where("(r.created_at, r.id) > (?, ?)", query.After.CreatedAt, query.After.ID.String())
	}
	var views []routeView
	if err := find.Find(&views).Error; err != nil {
		return nil, fmt.Errorf("routes の一覧の読み込み: %w", err)
	}
	routes := make([]model.Route, 0, len(views))
	for _, view := range views {
		routes = append(routes, view.route())
	}
	return routes, nil
}
