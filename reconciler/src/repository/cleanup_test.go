//go:build dbtest

package repository

import (
	"testing"

	"gorm.io/gorm"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/reconciler/model"
	"github.com/launchs-org/shared/database"
)

const cleanupWorkloadID = "0190a1b2-0000-7000-8000-0000000000a1"

// openWithVersions は、v1 から v5 まであり、今の版が v5 で、反映が終わっている Workload を入れた DB を返す。
func openWithVersions(test *testing.T) *gorm.DB {
	test.Helper()
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	insertTenant(test, db, readyTenantID, "ready", nil)
	insertWorkload(test, db, cleanupWorkloadID, readyTenantID, "web", "long_running", `[{"name":"A","value":"1"}]`, nil)
	execAll(test, db, `INSERT INTO specs (workload_id, version, image, image_digest, env, files, ports, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at)
		SELECT workload_id, number, image, image_digest, env, files, ports, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at FROM specs, generate_series(2, 5) number`,
		"UPDATE workloads SET spec_version = 5, settled_generation = generation")
	return db
}

// execAll は、SQL を順に実行する。
func execAll(test *testing.T, db *gorm.DB, statements ...string) {
	test.Helper()
	for _, statement := range statements {
		if err := db.Exec(statement).Error; err != nil {
			test.Fatal(err)
		}
	}
}

// TestCleanupRepository_OldVersions は、残す版、今の版、反映の途中、鍵の残る版を片付けず、名前の指紋が反映のときと同じになることを確かめる。
func TestCleanupRepository_OldVersions(test *testing.T) {
	db := openWithVersions(test)
	repo := NewCleanupRepository(db)
	expect := func(name string, want ...int) []model.OldVersion {
		test.Helper()
		page, err := repo.ListOldVersions(test.Context(), 2, model.CleanupCursor{})
		versions := page.Items
		if err != nil || len(versions) != len(want) {
			test.Fatalf("%s: %v のはずが %+v、%v でした", name, want, versions, err)
		}
		for index, version := range want {
			if versions[index].Version != version {
				test.Fatalf("%s: %v のはずが %+v でした", name, want, versions)
			}
		}
		return versions
	}
	versions := expect("新しい方から 2 つを残す", 1, 2, 3)
	execAll(test, db, "UPDATE workloads SET generation = generation + 1")
	expect("反映の途中")
	if deleted, err := repo.DeleteOldVersion(test.Context(), versions[0], 2); deleted || err != nil {
		test.Errorf("一覧の後で反映の途中になったら消さないはずが %v、%v でした", deleted, err)
	}
	execAll(test, db, "UPDATE workloads SET spec_version = 1, settled_generation = generation")
	expect("巻き戻した版は残す", 2, 3)
	for index, want := range []bool{false, true} {
		if prunable, err := repo.Prunable(test.Context(), versions[index], 2); err != nil || prunable != want {
			test.Errorf("版 %d を片付けてよいかは %v のはずが %v、%v でした", index+1, want, prunable, err)
		}
	}
	if deleted, err := repo.DeleteOldVersion(test.Context(), versions[0], 2); deleted || err != nil {
		test.Errorf("今の版になったら消さないはずが %v、%v でした", deleted, err)
	}

	execAll(test, db, `INSERT INTO workload_api_keys (id, workload_id, spec_version, token_hash, created_at, revoked_at) VALUES
		('0190a1b2-0000-7000-8000-0000000000c1', '`+cleanupWorkloadID+`', 2, 'x', now(), now()), ('0190a1b2-0000-7000-8000-0000000000c2', '`+cleanupWorkloadID+`', 1, 'x', now(), NULL)`)
	expect("鍵の残る版は後", 3)
	keyPage, err := repo.ListRevokedKeys(test.Context(), model.CleanupCursor{})
	keys := keyPage.Items
	if err != nil || len(keys) != 1 || keys[0].Version != 2 || keys[0].KeyID != "0190a1b2-0000-7000-8000-0000000000c1" || keys[0].Fingerprint != versions[1].Fingerprint {
		test.Fatalf("使えなくなった鍵が1つのはずが %+v、%v でした", keys, err)
	}
	for _, id := range []string{keys[0].KeyID, "0190a1b2-0000-7000-8000-0000000000c2"} {
		if err := repo.DeleteRevokedKey(test.Context(), id); err != nil {
			test.Fatal(err)
		}
	}
	var left int64
	if err := db.Table("workload_api_keys").Count(&left).Error; err != nil || left != 1 {
		test.Errorf("使える鍵は残るはずが %d 件、%v でした", left, err)
	}
	expect("鍵を片付けた後", 2, 3)
	if deleted, err := repo.DeleteOldVersion(test.Context(), versions[1], 2); !deleted || err != nil {
		test.Errorf("消すはずが %v、%v でした", deleted, err)
	}
	expect("消した後", 3)

	records, err := NewWorkloadRepository(db).List(test.Context())
	if err != nil {
		test.Fatal(err)
	}
	if want, err := records[0].Spec.Fingerprint(1); err != nil || want != versions[0].Fingerprint {
		test.Errorf("反映のときと同じ指紋のはずが %q と %q、%v でした", want, versions[0].Fingerprint, err)
	}
}

// TestCleanupRepository_Pages は、読めない版があっても、続きの位置から後ろの版をすべて返すことを確かめる。
func TestCleanupRepository_Pages(test *testing.T) {
	db := openWithVersions(test)
	execAll(test, db, `INSERT INTO specs (workload_id, version, image, image_digest, env, files, ports, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at)
		SELECT workload_id, number, image, image_digest, env, files, ports, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at FROM specs, generate_series(6, 50) number WHERE version = 1`,
		"UPDATE workloads SET spec_version = 50", `UPDATE specs SET env = '{"broken":true}' WHERE version <= 20`)
	repo := NewCleanupRepository(db)
	var found []int
	var cursor model.CleanupCursor
	for range 5 {
		page, err := repo.ListOldVersions(test.Context(), 2, cursor)
		if err != nil {
			test.Fatal(err)
		}
		for _, old := range page.Items {
			found = append(found, old.Version)
		}
		if cursor = page.Next; cursor == (model.CleanupCursor{}) {
			break
		}
	}
	if len(found) != 28 || found[0] != 21 || found[27] != 48 {
		test.Errorf("読める 21 から 48 を1度ずつ返すはずが %v でした", found)
	}
}

// TestCleanupRepository_ExistingIDs は、削除を受け付けた行も、あるものとして返すことを確かめる。
func TestCleanupRepository_ExistingIDs(test *testing.T) {
	db := openWithVersions(test)
	execAll(test, db, "UPDATE workloads SET delete_requested_at = now()")
	ids, err := NewCleanupRepository(db).ExistingIDs(test.Context())
	if err != nil || !ids.Tenants[readyTenantID] || !ids.Workloads[cleanupWorkloadID] || len(ids.Volumes) != 0 || len(ids.Routes) != 0 {
		test.Errorf("Tenant と Workload があるはずが %+v、%v でした", ids, err)
	}
}
