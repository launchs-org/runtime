//go:build dbtest

package repository

import (
	"testing"

	"github.com/launchs-org/watcher/base/fixture"

	"github.com/launchs-org/watcher/route/model"
)

// TestRouteRepository_Operations は、状態の書き込み、古い判断で上書きしないこと、削除を受け付けた行だけを消すことを確かめる。
func TestRouteRepository_Operations(test *testing.T) {
	db := fixture.OpenWithWorkloads(test)
	fixture.InsertRoute(test, db, fixture.WorkloadOne)
	repo := NewRouteRepository(db)
	reason := "理由"
	for _, state := range []model.RouteState{
		{Status: model.RouteReady, Reason: &reason, ObservedGeneration: 3},
		{Status: model.RouteCreating, ObservedGeneration: 2}, // 古い判断
	} {
		if err := repo.UpdateState(test.Context(), fixture.RouteID, state); err != nil {
			test.Fatal(err)
		}
	}
	routes, err := repo.List(test.Context())
	if err != nil || len(routes) != 1 || routes[0].Generation != 3 || *routes[0].Status != model.RouteReady || *routes[0].Reason != reason || *routes[0].ObservedGeneration != 3 {
		test.Fatalf("新しい判断が残るはずが %+v、%v でした", routes, err)
	}
	if err := repo.Delete(test.Context(), fixture.RouteID); err != nil {
		test.Fatal(err)
	}
	if routes, err = repo.List(test.Context()); err != nil || len(routes) != 1 {
		test.Fatalf("削除を受け付けていない行は残るはずが %d 件、%v でした", len(routes), err)
	}
	if err := db.Exec("UPDATE routes SET delete_requested_at = now()").Error; err != nil {
		test.Fatal(err)
	}
	if err := repo.Delete(test.Context(), fixture.RouteID); err != nil {
		test.Fatal(err)
	}
	if routes, err = repo.List(test.Context()); err != nil || len(routes) != 0 {
		test.Errorf("消えるはずが %d 件、%v でした", len(routes), err)
	}
}
