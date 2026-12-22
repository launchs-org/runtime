//go:build dbtest

package repository

import (
	"testing"
	"time"
)

// TestAPIKeyRepository_Revoke は、今の版の鍵と、反映の途中の鍵を使えなくしないことを確かめる。
func TestAPIKeyRepository_Revoke(test *testing.T) {
	db := openWithWorkloads(test)
	const keyID = "0190a1b2-0000-7000-8000-0000000000c1"
	exec := func(statement string) {
		test.Helper()
		if err := db.Exec(statement).Error; err != nil {
			test.Fatal(err)
		}
	}
	exec(`INSERT INTO workload_api_keys (id, workload_id, spec_version, token_hash, created_at) VALUES ('` + keyID + `', '` + workloadOne.String() + `', 1, 'x', now())`)
	exec(`INSERT INTO specs (workload_id, version, image, image_digest, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at)
		SELECT workload_id, 2, image, image_digest, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at FROM specs`)
	repo := NewAPIKeyRepository(db)
	for _, step := range []struct{ name, update string }{
		{"今の版", "UPDATE workloads SET settled_generation = generation"},
		{"反映の途中", "UPDATE workloads SET spec_version = 2, generation = generation + 1"},
	} {
		exec(step.update)
		keys, err := repo.ListStale(test.Context())
		if err != nil || len(keys) != 0 {
			test.Errorf("%s: 候補にならないはずが %+v、%v でした", step.name, keys, err)
		}
		if revoked, err := repo.Revoke(test.Context(), keyID, time.Now()); err != nil || revoked {
			test.Errorf("%s: 使えなくしないはずが %v、%v でした", step.name, revoked, err)
		}
	}
	exec("UPDATE workloads SET settled_generation = generation")
	keys, err := repo.ListStale(test.Context())
	if err != nil || len(keys) != 1 || keys[0].ID != keyID || keys[0].SpecVersion != 1 || keys[0].WorkloadID != workloadOne || keys[0].TenantID != tenantID {
		test.Fatalf("古い版の鍵が1つのはずが %+v、%v でした", keys, err)
	}
	for _, want := range []bool{true, false} {
		if revoked, err := repo.Revoke(test.Context(), keyID, time.Now()); err != nil || revoked != want {
			test.Errorf("1回だけ使えなくするはずが %v、%v でした", revoked, err)
		}
	}
}
