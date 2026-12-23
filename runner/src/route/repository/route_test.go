//go:build dbtest

package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/route/model"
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

// TestRouteRepository_Operations は、保存、一覧の絞り込み、host と path の重なり、付け替えを確かめる。
func TestRouteRepository_Operations(test *testing.T) {
	fixture := newFixture(test)
	repo := NewRouteRepository(fixture.db)
	tenant, other := fixture.createTenant(test), fixture.createTenant(test)
	web, admin := fixture.createTarget(test, tenant, "web"), fixture.createTarget(test, tenant, "admin")
	foreign := fixture.createTarget(test, other, "web")

	root := buildRoute(test, tenant, web, "a.example.com", "/")
	for _, route := range []model.Route{root, buildRoute(test, tenant, admin, "a.example.com", "/admin")} {
		if err := repo.Create(test.Context(), route); err != nil {
			test.Fatal(err)
		}
	}
	for name, testCase := range map[string]struct {
		route model.Route
		want  error
	}{
		"同じ host と path":       {buildRoute(test, tenant, web, "a.example.com", "/"), model.ErrRouteConflict},
		"他の Tenant の host":     {buildRoute(test, other, foreign, "a.example.com", "/x"), model.ErrHostTaken},
		"host も path も同じ":      {buildRoute(test, other, foreign, "a.example.com", "/"), model.ErrHostTaken},
		"他の Tenant の Workload": {buildRoute(test, tenant, foreign, "b.example.com", "/"), rule.ErrWorkloadNotFound},
	} {
		if err := repo.Create(test.Context(), testCase.route); !errors.Is(err, testCase.want) {
			test.Errorf("%s は %v のはずが %v でした", name, testCase.want, err)
		}
	}

	listed, err := repo.List(test.Context(), model.RouteQuery{TenantID: tenant, Limit: 10})
	if err != nil || len(listed) != 2 {
		test.Fatalf("2件のはずが %d 件、%v でした", len(listed), err)
	}
	cursor := listed[0].Cursor()
	if rest, err := repo.List(test.Context(), model.RouteQuery{TenantID: tenant, After: &cursor, Limit: 10}); err != nil || len(rest) != 1 {
		test.Errorf("続きは1件のはずが %d 件、%v でした", len(rest), err)
	}
	if only, err := repo.List(test.Context(), model.RouteQuery{TenantID: tenant, WorkloadID: web, Limit: 10}); err != nil || len(only) != 1 {
		test.Errorf("向け先で絞ると1件のはずが %d 件、%v でした", len(only), err)
	}

	id := root.Record().ID
	retarget := func(target, port string) error {
		_, err := repo.Update(test.Context(), id, func(route *model.Route) error {
			return route.Retarget(model.RouteChange{WorkloadID: &target, Port: &port}, time.Now())
		})
		return err
	}
	if err := retarget(foreign.String(), "web"); !errors.Is(err, rule.ErrWorkloadNotFound) {
		test.Errorf("他の Tenant へは ErrWorkloadNotFound のはずが %v でした", err)
	}
	var invalid *rule.InputError
	if err := retarget(admin.String(), "none"); !errors.As(err, &invalid) {
		test.Errorf("無いポートは入力の誤りのはずが %v でした", err)
	}
	if err := fixture.db.Exec("UPDATE routes SET status = 'ready', observed_generation = 1 WHERE id = ?", id.String()).Error; err != nil {
		test.Fatal(err)
	}
	if err := retarget(admin.String(), "web"); err != nil {
		test.Fatal(err)
	}
	got, err := repo.Get(test.Context(), id)
	if err != nil || got.Record().WorkloadID != admin || got.Record().Generation != 2 || got.Status() != model.RouteCreating || got.Record().Status == nil {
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

// TestRouteRepository_SameTimestamp は、変更の時刻が前の書き込みと同じでも、削除の受け付けが保存されることを確かめる。
func TestRouteRepository_SameTimestamp(test *testing.T) {
	fixture := newFixture(test)
	repo := NewRouteRepository(fixture.db)
	tenant := fixture.createTenant(test)
	route := buildRoute(test, tenant, fixture.createTarget(test, tenant, "web"), "a.example.com", "/")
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
