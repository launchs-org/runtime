//go:build dbtest

package repository

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/launchs-org/runner/model"
)

// TestRouteRepository_HostConcurrent は、複数の Tenant が同時に同じ host を作っても、1つの Tenant だけが使えることを確かめる。
func TestRouteRepository_HostConcurrent(test *testing.T) {
	fixture := newWorkloadFixture(test)
	repo := NewRouteRepository(fixture.db)
	for round := range 5 {
		host := fmt.Sprintf("r%d.example.com", round)
		var group sync.WaitGroup
		results := make(chan error, 6)
		for range 6 {
			tenant := fixture.createTenant(test, 10)
			web := fixture.createTarget(test, tenant.ID(), "web")
			route := buildRoute(test, tenant.ID(), web.ID(), host, "/")
			group.Go(func() { results <- repo.Create(test.Context(), route) })
		}
		group.Wait()
		close(results)
		created := 0
		for err := range results {
			switch {
			case err == nil:
				created++
			case !errors.Is(err, model.ErrHostTaken):
				test.Errorf("ErrHostTaken のはずが %v でした", err)
			}
		}
		if created != 1 {
			test.Errorf("1つだけのはずが %d 個できました", created)
		}
	}
}

// TestRouteRepository_TargetDeletedConcurrently は、向け先の削除と同時に作っても、宙に浮いた Route が残らないことを確かめる。
func TestRouteRepository_TargetDeletedConcurrently(test *testing.T) {
	fixture := newWorkloadFixture(test)
	repo := NewRouteRepository(fixture.db)
	tenant := fixture.createTenant(test, 20)
	for round := range 15 {
		web := fixture.createTarget(test, tenant.ID(), fmt.Sprintf("web%d", round))
		route := buildRoute(test, tenant.ID(), web.ID(), fmt.Sprintf("d%d.example.com", round), "/")
		var group sync.WaitGroup
		var createErr, deleteErr error
		group.Go(func() { createErr = repo.Create(test.Context(), route) })
		group.Go(func() { deleteErr = fixture.deleteTarget(test, web.ID()) })
		group.Wait()
		routeWon := createErr == nil && errors.Is(deleteErr, model.ErrRouteTargetsWorkload)
		deleteWon := deleteErr == nil && errors.Is(createErr, model.ErrWorkloadDeleting)
		if !routeWon && !deleteWon {
			test.Errorf("どちらか片方だけが通るはずが、作成 %v、削除 %v でした", createErr, deleteErr)
		}
	}
}

// TestRouteRepository_Constraint は、アプリの確認を通らなくても、DB の制約が host の取り合いを断ることを確かめる。
func TestRouteRepository_Constraint(test *testing.T) {
	fixture := newWorkloadFixture(test)
	insert := func() error {
		tenant := fixture.createTenant(test, 10)
		row := newRouteRow(buildRoute(test, tenant.ID(), fixture.createTarget(test, tenant.ID(), "web").ID(), "a.example.com", "/"))
		row.Path = "/" + row.ID
		return fixture.db.Create(&row).Error
	}
	if err := insert(); err != nil {
		test.Fatal(err)
	}
	if err := insert(); !errors.Is(routeInsertError(err), model.ErrHostTaken) {
		test.Errorf("ErrHostTaken のはずが %v でした", err)
	}
}
