//go:build dbtest

package repository

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/launchs-org/runner/route/model"
)

// TestRouteRepository_HostConcurrent は、複数の Tenant が同時に同じ host を作っても、1つの Tenant だけが使えることを確かめる。
func TestRouteRepository_HostConcurrent(test *testing.T) {
	fixture := newFixture(test)
	repo := NewRouteRepository(fixture.db)
	for round := range 5 {
		host := fmt.Sprintf("r%d.example.com", round)
		var group sync.WaitGroup
		results := make(chan error, 6)
		for range 6 {
			tenant := fixture.createTenant(test)
			web := fixture.createTarget(test, tenant, "web")
			route := buildRoute(test, tenant, web, host, "/")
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

// TestRouteRepository_Constraint は、アプリの確認を通らなくても、DB の制約が host の取り合いを断ることを確かめる。
func TestRouteRepository_Constraint(test *testing.T) {
	fixture := newFixture(test)
	insert := func() error {
		tenant := fixture.createTenant(test)
		row := newRouteRow(buildRoute(test, tenant, fixture.createTarget(test, tenant, "web"), "a.example.com", "/"))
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
