//go:build dbtest

package repository

import (
	"testing"

	"gorm.io/gorm"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

const testRouteID = "0190a1b2-0000-7000-8000-0000000000d1"

// insertRoute は、Workload に向いた Route の行(世代 3)を入れる。
func insertRoute(test *testing.T, db *gorm.DB, workloadID sharedmodel.WorkloadID) {
	test.Helper()
	err := db.Exec(`INSERT INTO routes (id, tenant_id, host, path, workload_id, port, generation, created_at, updated_at)
		VALUES (?, ?, 'a.example.com', '/', ?, 'http', 3, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`, testRouteID, tenantID.String(), workloadID.String()).Error
	if err != nil {
		test.Fatal(err)
	}
}

// TestRouteRepository_Operations は、状態の書き込み、古い判断で上書きしないこと、削除を受け付けた行だけを消すことを確かめる。
func TestRouteRepository_Operations(test *testing.T) {
	db := openWithWorkloads(test)
	insertRoute(test, db, workloadOne)
	repo := NewRouteRepository(db)
	reason := "理由"
	for _, state := range []model.RouteState{
		{Status: model.RouteReady, Reason: &reason, ObservedGeneration: 3},
		{Status: model.RouteCreating, ObservedGeneration: 2}, // 古い判断
	} {
		if err := repo.UpdateState(test.Context(), testRouteID, state); err != nil {
			test.Fatal(err)
		}
	}
	routes, err := repo.List(test.Context())
	if err != nil || len(routes) != 1 || routes[0].Generation != 3 || *routes[0].Status != model.RouteReady || *routes[0].Reason != reason || *routes[0].ObservedGeneration != 3 {
		test.Fatalf("新しい判断が残るはずが %+v、%v でした", routes, err)
	}
	if err := repo.Delete(test.Context(), testRouteID); err != nil {
		test.Fatal(err)
	}
	if routes, err = repo.List(test.Context()); err != nil || len(routes) != 1 {
		test.Fatalf("削除を受け付けていない行は残るはずが %d 件、%v でした", len(routes), err)
	}
	if err := db.Exec("UPDATE routes SET delete_requested_at = now()").Error; err != nil {
		test.Fatal(err)
	}
	if err := repo.Delete(test.Context(), testRouteID); err != nil {
		test.Fatal(err)
	}
	if routes, err = repo.List(test.Context()); err != nil || len(routes) != 0 {
		test.Errorf("消えるはずが %d 件、%v でした", len(routes), err)
	}
}
