//go:build dbtest

package repository

import (
	"testing"
	"time"

	"github.com/launchs-org/watcher/base/fixture"

	"gorm.io/gorm"

	"github.com/launchs-org/watcher/api_key/model"
)

// TestAPIKeyRepository_Revoke は、今の版の鍵と、反映の途中の鍵を使えなくしないことを確かめる。
func TestAPIKeyRepository_Revoke(test *testing.T) {
	db := fixture.OpenWithWorkloads(test)
	const keyID = "0190a1b2-0000-7000-8000-0000000000c1"
	exec := func(statement string) {
		test.Helper()
		if err := db.Exec(statement).Error; err != nil {
			test.Fatal(err)
		}
	}
	exec(`INSERT INTO workload_api_keys (id, workload_id, spec_version, token_hash, created_at) VALUES ('` + keyID + `', '` + fixture.WorkloadOne.String() + `', 1, 'x', now())`)
	exec(`INSERT INTO specs (workload_id, version, image, image_digest, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at)
		SELECT workload_id, 2, image, image_digest, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at FROM specs`)
	repo, key := NewAPIKeyRepository(db), model.StaleKey{ID: keyID, WorkloadID: fixture.WorkloadOne, SpecVersion: 1}
	for _, step := range []struct{ name, update string }{
		{"今の版", "UPDATE workloads SET settled_generation = generation"},
		{"反映の途中", "UPDATE workloads SET spec_version = 2, generation = generation + 1"},
	} {
		exec(step.update)
		keys, err := repo.ListStale(test.Context())
		if err != nil || len(keys) != 0 {
			test.Errorf("%s: 候補にならないはずが %+v、%v でした", step.name, keys, err)
		}
		if revoked, err := repo.Revoke(test.Context(), key, time.Now()); err != nil || revoked {
			test.Errorf("%s: 使えなくしないはずが %v、%v でした", step.name, revoked, err)
		}
	}
	exec("UPDATE workloads SET settled_generation = generation")
	assertRevokeWaits(test, db, repo, key)
	keys, err := repo.ListStale(test.Context())
	if err != nil || len(keys) != 1 || keys[0].ID != keyID || keys[0].SpecVersion != 1 || keys[0].WorkloadID != fixture.WorkloadOne || keys[0].TenantID != fixture.TenantID {
		test.Fatalf("古い版の鍵が1つのはずが %+v、%v でした", keys, err)
	}
	for _, want := range []bool{true, false} {
		if revoked, err := repo.Revoke(test.Context(), key, time.Now()); err != nil || revoked != want {
			test.Errorf("1回だけ使えなくするはずが %v、%v でした", revoked, err)
		}
	}
}

// assertRevokeWaits は、巻き戻しの途中(行をロックしている間)は待ち、巻き戻しが確定したら使えなくしないことを確かめる。
// 終わったら、v2 への反映が終わった状態に戻す。
func assertRevokeWaits(test *testing.T, db *gorm.DB, repo *APIKeyRepository, key model.StaleKey) {
	test.Helper()
	rollback := db.Begin()
	if err := rollback.Exec("UPDATE workloads SET spec_version = 1, generation = generation + 1 WHERE id = ?", key.WorkloadID.String()).Error; err != nil {
		test.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() {
		revoked, err := repo.Revoke(test.Context(), key, time.Now())
		if err != nil {
			test.Error(err)
		}
		done <- revoked
	}()
	select {
	case <-done:
		test.Error("巻き戻しが終わるまで待つはずです")
	case <-time.After(300 * time.Millisecond):
	}
	if err := rollback.Commit().Error; err != nil {
		test.Fatal(err)
	}
	if revoked := <-done; revoked {
		test.Error("今の版に戻った鍵を使えなくしました")
	}
	if err := db.Exec("UPDATE workloads SET spec_version = 2, settled_generation = generation").Error; err != nil {
		test.Fatal(err)
	}
}
