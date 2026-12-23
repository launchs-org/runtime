//go:build dbtest

package crosstest

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	routemodel "github.com/launchs-org/runner/route/model"
	routerepository "github.com/launchs-org/runner/route/repository"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// buildRoute は、web のポートに向ける Route を作る。
func buildRoute(test *testing.T, tenantID sharedmodel.TenantID, workloadID sharedmodel.WorkloadID, host, path string) routemodel.Route {
	test.Helper()
	id, err := routemodel.NewRouteID()
	if err != nil {
		test.Fatal(err)
	}
	route, err := routemodel.NewRoute(id, tenantID, routemodel.RouteInput{Host: host, Path: path, WorkloadID: workloadID.String(), Port: "web"}, time.Now())
	if err != nil {
		test.Fatal(err)
	}
	return route
}

// createTarget は、http のポート web を持つ Workload を作る。
func (fixture *workloadFixture) createTarget(test *testing.T, tenantID sharedmodel.TenantID, name string) model.Workload {
	test.Helper()
	count := 1
	workload, spec := fixture.build(test, tenantID, model.WorkloadInput{
		Name: name, Type: "long_running", Count: &count, Spec: model.SpecInput{Ports: []model.PortInput{{Name: "web", Port: 8080, Protocol: "http"}}},
	})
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
func deleteRoute(test *testing.T, repo *routerepository.RouteRepository, id sharedmodel.RouteID) {
	test.Helper()
	if _, err := repo.Update(test.Context(), id, func(route *routemodel.Route) error { route.RequestDelete(time.Now()); return nil }); err != nil {
		test.Fatal(err)
	}
}

// TestRoute_ProtectsTarget は、Route が向いている Workload の削除と、ポートを無くすデプロイと巻き戻しを断ることを確かめる。
func TestRoute_ProtectsTarget(test *testing.T) {
	fixture := newWorkloadFixture(test)
	repo := routerepository.NewRouteRepository(fixture.db)
	tenantID := fixture.createTenant(test)
	web := fixture.createTarget(test, tenantID, "web")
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
	route := buildRoute(test, tenantID, web.ID(), "a.example.com", "/")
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
	if err := repo.Create(test.Context(), buildRoute(test, tenantID, web.ID(), "b.example.com", "/")); !errors.Is(err, rule.ErrWorkloadDeleting) {
		test.Errorf("削除中の Workload には ErrWorkloadDeleting のはずが %v でした", err)
	}
}

// TestRoute_TenantDeleting は、削除中の Tenant には作れず、Tenant の行を消すと Route も一緒に消えることを確かめる。
func TestRoute_TenantDeleting(test *testing.T) {
	fixture := newWorkloadFixture(test)
	repo := routerepository.NewRouteRepository(fixture.db)
	tenantID := fixture.createTenant(test)
	web := fixture.createTarget(test, tenantID, "web")
	if err := repo.Create(test.Context(), buildRoute(test, tenantID, web.ID(), "a.example.com", "/")); err != nil {
		test.Fatal(err)
	}
	if err := fixture.db.Exec("UPDATE tenants SET delete_requested_at = now() WHERE id = ?", tenantID.String()).Error; err != nil {
		test.Fatal(err)
	}
	if err := repo.Create(test.Context(), buildRoute(test, tenantID, web.ID(), "a.example.com", "/x")); !errors.Is(err, rule.ErrTenantDeleting) {
		test.Errorf("ErrTenantDeleting のはずが %v でした", err)
	}
	if err := fixture.deleteTarget(test, web.ID()); err != nil {
		test.Errorf("Tenant が削除中なら、Route があっても断らないはずが %v でした", err)
	}
	if err := fixture.db.Exec("DELETE FROM tenants WHERE id = ?", tenantID.String()).Error; err != nil {
		test.Fatal(err)
	}
	var left int64
	if err := fixture.db.Table("routes").Count(&left).Error; err != nil {
		test.Fatal(err)
	}
	if left != 0 {
		test.Errorf("Route は残らないはずが %d 件でした", left)
	}
}

// TestRoute_TargetDeletedConcurrently は、向け先の削除と同時に作っても、宙に浮いた Route が残らないことを確かめる。
func TestRoute_TargetDeletedConcurrently(test *testing.T) {
	fixture := newWorkloadFixture(test)
	repo := routerepository.NewRouteRepository(fixture.db)
	tenantID := fixture.createTenant(test)
	for round := range 15 {
		web := fixture.createTarget(test, tenantID, fmt.Sprintf("web%d", round))
		route := buildRoute(test, tenantID, web.ID(), fmt.Sprintf("d%d.example.com", round), "/")
		var group sync.WaitGroup
		var createErr, deleteErr error
		group.Go(func() { createErr = repo.Create(test.Context(), route) })
		group.Go(func() { deleteErr = fixture.deleteTarget(test, web.ID()) })
		group.Wait()
		routeWon := createErr == nil && errors.Is(deleteErr, model.ErrRouteTargetsWorkload)
		deleteWon := deleteErr == nil && errors.Is(createErr, rule.ErrWorkloadDeleting)
		if !routeWon && !deleteWon {
			test.Errorf("どちらか片方だけが通るはずが、作成 %v、削除 %v でした", createErr, deleteErr)
		}
	}
}
