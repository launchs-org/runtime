//go:build dbtest

package repository

import (
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TestRouteRepository_List は、向け先の、反映し終わった版と今の版のポートを分けて読むことと、削除中は作らないことを確かめる。
func TestRouteRepository_List(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	const workloadID, live, going = "0190a1b2-0000-7000-8000-0000000000a1", sharedmodel.RouteID("0190a1b2-0000-7000-8000-0000000000d1"), sharedmodel.RouteID("0190a1b2-0000-7000-8000-0000000000d2")
	fixture.InsertTenant(test, db, fixture.ReadyTenantID, "ready", nil)
	fixture.InsertWorkload(test, db, workloadID, fixture.ReadyTenantID, "api", "long_running", "[]", nil)
	for _, statement := range []string{
		`INSERT INTO routes (id, tenant_id, host, path, workload_id, port, generation, delete_requested_at, created_at, updated_at) VALUES
			('` + live.String() + `', '` + fixture.ReadyTenantID + `', 'a.example.com', '/api', '` + workloadID + `', 'http', 4, NULL, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00'),
			('` + going.String() + `', '` + fixture.ReadyTenantID + `', 'a.example.com', '/', '` + workloadID + `', 'http', 1, now(), '2026-12-22 00:00:01+00', '2026-12-22 00:00:00+00')`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			test.Fatal(err)
		}
	}
	repo := NewRouteRepository(db)
	routes, err := repo.List(test.Context())
	if err != nil || len(routes) != 2 || !routes[1].DeleteRequested {
		test.Fatalf("2件が読めるはずが %+v、%v でした", routes, err)
	}
	if route := routes[0]; route.ID != live || route.WorkloadName != "api" || route.Host != "a.example.com" || route.Path != "/api" ||
		route.Generation != 4 || !route.TenantReady || len(route.CurrentPorts) != 1 || len(route.OlderPorts) != 0 {
		test.Errorf("反映し終わる前の形が違います: %+v", route)
	}

	// v1 の反映が終わった後、番号を変えた v2 にする
	for _, statement := range []string{
		`INSERT INTO specs (workload_id, version, image, image_digest, ports, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at)
			SELECT workload_id, 2, image, image_digest, '[{"name":"http","port":8080,"protocol":"http"}]', cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at FROM specs`,
		`UPDATE workloads SET spec_version = 2, observed_spec_version = 1`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			test.Fatal(err)
		}
	}
	routes, err = repo.List(test.Context())
	if err != nil || len(routes[0].OlderPorts) != 1 || routes[0].OlderPorts[0][0].Port != 80 || routes[0].CurrentPorts[0].Port != 8080 {
		test.Errorf("反映し終わった版は 80、今の版は 8080 のはずが %+v、%v でした", routes, err)
	}
	// 今の版の反映が終わっていれば、前の版は見ない
	if err := db.Exec("UPDATE workloads SET observed_spec_version = 2").Error; err != nil {
		test.Fatal(err)
	}
	if routes, err = repo.List(test.Context()); err != nil || len(routes[0].OlderPorts) != 0 {
		test.Errorf("前の版は見ないはずが %+v、%v でした", routes, err)
	}
	for id, want := range map[sharedmodel.RouteID]bool{live: true, going: false} {
		if got, err := repo.Wanted(test.Context(), id); err != nil || got != want {
			test.Errorf("%s は %v のはずが %v、%v でした", id, want, got, err)
		}
	}
}
