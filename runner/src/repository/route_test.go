//go:build dbtest

package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// buildRoute は、web のポートに向ける Route を作る。
func buildRoute(test *testing.T, tenantID sharedmodel.TenantID, workloadID sharedmodel.WorkloadID, host, path string) model.Route {
	test.Helper()
	id, err := model.NewRouteID()
	if err != nil {
		test.Fatal(err)
	}
	route, err := model.NewRoute(id, tenantID, model.RouteInput{Host: host, Path: path, WorkloadID: workloadID.String(), Port: "web"}, time.Now())
	if err != nil {
		test.Fatal(err)
	}
	return route
}

// createTarget は、http のポート web を持つ Workload を作る。
func (fixture *workloadFixture) createTarget(test *testing.T, tenantID sharedmodel.TenantID, name string) model.Workload {
	test.Helper()
	workload, spec := fixture.build(test, tenantID, name, time.Now())
	if err := fixture.repo.Create(test.Context(), workload, spec); err != nil {
		test.Fatal(err)
	}
	return workload
}

// deleteTarget は、Workload の削除を受け付ける。
func (fixture *workloadFixture) deleteTarget(test *testing.T, id sharedmodel.WorkloadID) error {
	test.Helper()
	_, err := fixture.repo.Update(test.Context(), id, func(workload *model.Workload) error {
		workload.RequestDelete(time.Now())
		return nil
	})
	return err
}

// deleteRoute は、Route の削除を受け付ける。
func deleteRoute(test *testing.T, repo *RouteRepository, id sharedmodel.RouteID) {
	test.Helper()
	if _, err := repo.Update(test.Context(), id, func(route *model.Route) error { route.RequestDelete(time.Now()); return nil }); err != nil {
		test.Fatal(err)
	}
}

// TestRouteRepository_Operations は、保存、一覧の絞り込み、host と path の重なり、付け替えを確かめる。
func TestRouteRepository_Operations(test *testing.T) {
	fixture := newWorkloadFixture(test)
	repo := NewRouteRepository(fixture.db)
	tenant, other := fixture.createTenant(test, 10), fixture.createTenant(test, 10)
	web, admin := fixture.createTarget(test, tenant.ID(), "web"), fixture.createTarget(test, tenant.ID(), "admin")
	foreign := fixture.createTarget(test, other.ID(), "web")

	root := buildRoute(test, tenant.ID(), web.ID(), "a.example.com", "/")
	for _, route := range []model.Route{root, buildRoute(test, tenant.ID(), admin.ID(), "a.example.com", "/admin")} {
		if err := repo.Create(test.Context(), route); err != nil {
			test.Fatal(err)
		}
	}
	for name, testCase := range map[string]struct {
		route model.Route
		want  error
	}{
		"同じ host と path":       {buildRoute(test, tenant.ID(), web.ID(), "a.example.com", "/"), model.ErrRouteConflict},
		"他の Tenant の host":     {buildRoute(test, other.ID(), foreign.ID(), "a.example.com", "/x"), model.ErrHostTaken},
		"host も path も同じ":      {buildRoute(test, other.ID(), foreign.ID(), "a.example.com", "/"), model.ErrHostTaken},
		"他の Tenant の Workload": {buildRoute(test, tenant.ID(), foreign.ID(), "b.example.com", "/"), model.ErrWorkloadNotFound},
	} {
		if err := repo.Create(test.Context(), testCase.route); !errors.Is(err, testCase.want) {
			test.Errorf("%s は %v のはずが %v でした", name, testCase.want, err)
		}
	}

	listed, err := repo.List(test.Context(), model.RouteQuery{TenantID: tenant.ID(), Limit: 10})
	if err != nil || len(listed) != 2 {
		test.Fatalf("2件のはずが %d 件、%v でした", len(listed), err)
	}
	cursor := listed[0].Cursor()
	if rest, err := repo.List(test.Context(), model.RouteQuery{TenantID: tenant.ID(), After: &cursor, Limit: 10}); err != nil || len(rest) != 1 {
		test.Errorf("続きは1件のはずが %d 件、%v でした", len(rest), err)
	}
	if only, err := repo.List(test.Context(), model.RouteQuery{TenantID: tenant.ID(), WorkloadID: web.ID(), Limit: 10}); err != nil || len(only) != 1 {
		test.Errorf("向け先で絞ると1件のはずが %d 件、%v でした", len(only), err)
	}

	id := root.Record().ID
	retarget := func(target, port string) error {
		_, err := repo.Update(test.Context(), id, func(route *model.Route) error {
			return route.Retarget(model.RouteChange{WorkloadID: &target, Port: &port}, time.Now())
		})
		return err
	}
	if err := retarget(foreign.ID().String(), "web"); !errors.Is(err, model.ErrWorkloadNotFound) {
		test.Errorf("他の Tenant へは ErrWorkloadNotFound のはずが %v でした", err)
	}
	var invalid *rule.InputError
	if err := retarget(admin.ID().String(), "none"); !errors.As(err, &invalid) {
		test.Errorf("無いポートは入力の誤りのはずが %v でした", err)
	}
	if err := fixture.db.Exec("UPDATE routes SET status = 'ready', observed_generation = 1 WHERE id = ?", id.String()).Error; err != nil {
		test.Fatal(err)
	}
	if err := retarget(admin.ID().String(), "web"); err != nil {
		test.Fatal(err)
	}
	got, err := repo.Get(test.Context(), id)
	if err != nil || got.Record().WorkloadID != admin.ID() || got.Record().Generation != 2 || got.Status() != model.RouteCreating || got.Record().Status == nil {
		test.Errorf("admin に向き、watcher の列が残り、creating のはずが %+v、%v でした", got.Record(), err)
	}
	const missing = "01997a3e-0000-7000-8000-000000000009"
	if _, err := repo.Get(test.Context(), missing); !errors.Is(err, model.ErrRouteNotFound) {
		test.Errorf("ErrRouteNotFound のはずが %v でした", err)
	}
	if _, err := repo.Update(test.Context(), missing, nil); !errors.Is(err, model.ErrRouteNotFound) {
		test.Errorf("ErrRouteNotFound のはずが %v でした", err)
	}
	if _, err := repo.List(test.Context(), model.RouteQuery{TenantID: missing, Limit: 1}); !errors.Is(err, rule.ErrTenantNotFound) {
		test.Errorf("ErrTenantNotFound のはずが %v でした", err)
	}
}

// TestRouteRepository_ProtectsTarget は、Route が向いている Workload の削除と、ポートを無くすデプロイと巻き戻しを断ることを確かめる。
func TestRouteRepository_ProtectsTarget(test *testing.T) {
	fixture := newWorkloadFixture(test)
	repo := NewRouteRepository(fixture.db)
	tenant := fixture.createTenant(test, 10)
	web := fixture.createTarget(test, tenant.ID(), "web")
	deploy := func(ports []model.PortRecord) error {
		_, err := fixture.repo.Deploy(test.Context(), web.ID(), nil, func(state model.DeployState) (*model.DeployChange, error) {
			spec := state.Current
			spec.Version, spec.Ports = state.NextVersion(), ports
			record := state.Workload.Record()
			record.SpecVersion = spec.Version
			return &model.DeployChange{Workload: model.RestoreWorkload(record), Spec: spec}, nil
		})
		return err
	}
	rollback := func(version int) error {
		_, err := fixture.repo.Rollback(test.Context(), web.ID(), version, func(workload *model.Workload, target *model.SpecRecord) error {
			return workload.Rollback(version, target, time.Now())
		})
		return err
	}
	http := []model.PortRecord{{Name: "web", Port: 8080, Protocol: "http"}}
	// v1 は web あり、v2 は無し、v3 は番号を変えて web あり
	for _, ports := range [][]model.PortRecord{{}, http} {
		if err := deploy(ports); err != nil {
			test.Fatal(err)
		}
	}
	route := buildRoute(test, tenant.ID(), web.ID(), "a.example.com", "/")
	if err := repo.Create(test.Context(), route); err != nil {
		test.Fatal(err)
	}
	if err := deploy([]model.PortRecord{{Name: "web", Port: 80, Protocol: "tcp"}}); !errors.Is(err, model.ErrPortUsedByRoute) {
		test.Errorf("http でなくすのは ErrPortUsedByRoute のはずが %v でした", err)
	}
	if err := rollback(2); !errors.Is(err, model.ErrPortUsedByRoute) {
		test.Errorf("ポートの無い版への巻き戻しは ErrPortUsedByRoute のはずが %v でした", err)
	}
	if err := rollback(1); err != nil {
		test.Errorf("web のある版へは戻せるはずが %v でした", err)
	}
	if err := fixture.deleteTarget(test, web.ID()); !errors.Is(err, model.ErrRouteTargetsWorkload) {
		test.Errorf("ErrRouteTargetsWorkload のはずが %v でした", err)
	}
	// 台数の変更は、Route があってもできる
	if _, err := fixture.repo.Update(test.Context(), web.ID(), func(*model.Workload) error { return nil }); err != nil {
		test.Error(err)
	}
	// 削除を受け付けた Route は数えない
	deleteRoute(test, repo, route.Record().ID)
	if err := rollback(2); err != nil {
		test.Errorf("Route を消した後は戻せるはずが %v でした", err)
	}
	if err := fixture.deleteTarget(test, web.ID()); err != nil {
		test.Errorf("Route を消した後は消せるはずが %v でした", err)
	}
	if err := repo.Create(test.Context(), buildRoute(test, tenant.ID(), web.ID(), "b.example.com", "/")); !errors.Is(err, model.ErrWorkloadDeleting) {
		test.Errorf("削除中の Workload には ErrWorkloadDeleting のはずが %v でした", err)
	}
}

// TestRouteRepository_TenantDeleting は、削除中の Tenant には作れず、Tenant の行を消すと Route も一緒に消えることを確かめる。
func TestRouteRepository_TenantDeleting(test *testing.T) {
	fixture := newWorkloadFixture(test)
	repo := NewRouteRepository(fixture.db)
	tenant := fixture.createTenant(test, 10)
	web := fixture.createTarget(test, tenant.ID(), "web")
	if err := repo.Create(test.Context(), buildRoute(test, tenant.ID(), web.ID(), "a.example.com", "/")); err != nil {
		test.Fatal(err)
	}
	if err := fixture.db.Exec("UPDATE tenants SET delete_requested_at = now() WHERE id = ?", tenant.ID().String()).Error; err != nil {
		test.Fatal(err)
	}
	if err := repo.Create(test.Context(), buildRoute(test, tenant.ID(), web.ID(), "a.example.com", "/x")); !errors.Is(err, rule.ErrTenantDeleting) {
		test.Errorf("ErrTenantDeleting のはずが %v でした", err)
	}
	if err := fixture.deleteTarget(test, web.ID()); err != nil {
		test.Errorf("Tenant が削除中なら、Route があっても断らないはずが %v でした", err)
	}
	if err := fixture.db.Exec("DELETE FROM tenants WHERE id = ?", tenant.ID().String()).Error; err != nil {
		test.Fatal(err)
	}
	if left := countRows(test, fixture.db, "routes", ""); left != 0 {
		test.Errorf("Route は残らないはずが %d 件でした", left)
	}
}

// TestRouteRepository_SameTimestamp は、変更の時刻が前の書き込みと同じでも、削除の受け付けが保存されることを確かめる。
func TestRouteRepository_SameTimestamp(test *testing.T) {
	fixture := newWorkloadFixture(test)
	repo := NewRouteRepository(fixture.db)
	tenant := fixture.createTenant(test, 10)
	route := buildRoute(test, tenant.ID(), fixture.createTarget(test, tenant.ID(), "web").ID(), "a.example.com", "/")
	if err := repo.Create(test.Context(), route); err != nil {
		test.Fatal(err)
	}
	if _, err := repo.Update(test.Context(), route.Record().ID, func(target *model.Route) error {
		target.RequestDelete(route.Record().UpdatedAt)
		return nil
	}); err != nil {
		test.Fatal(err)
	}
	if got, err := repo.Get(test.Context(), route.Record().ID); err != nil || got.Status() != model.RouteDeleting {
		test.Errorf("deleting で保存されるはずが %s、%v でした", got.Status(), err)
	}
}
