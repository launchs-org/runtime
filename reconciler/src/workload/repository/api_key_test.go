//go:build dbtest

package repository

import (
	"bytes"
	"testing"
	"time"

	"github.com/launchs-org/reconciler/base/fixture"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/reconciler/workload/model"
	"github.com/launchs-org/shared/database"
)

// TestAPIKeyRepository_Create は、使える鍵が版ごとに1つだけできることと、使えなくなった後は新しく作れることを確かめる。
func TestAPIKeyRepository_Create(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	const workloadID, firstID, secondID = "0190a1b2-0000-7000-8000-0000000000a1", "0190a1b2-0000-7000-8000-0000000000c1", "0190a1b2-0000-7000-8000-0000000000c2"
	fixture.InsertTenant(test, db, fixture.ReadyTenantID, "ready", nil)
	fixture.InsertWorkload(test, db, workloadID, fixture.ReadyTenantID, "api", "long_running", "[]", nil)
	repo := NewAPIKeyRepository(db)
	if _, found, err := repo.Active(test.Context(), workloadID, 1); found || err != nil {
		test.Fatalf("まだ無いはずが %v、%v でした", found, err)
	}
	create := func(id string) {
		test.Helper()
		if err := repo.Create(test.Context(), workloadID, 1, model.APIKeyRecord{ID: id, TokenHash: []byte(id)}, time.Now()); err != nil {
			test.Fatal(err)
		}
	}
	expect := func(id string) {
		test.Helper()
		key, found, err := repo.Active(test.Context(), workloadID, 1)
		if err != nil || !found || key.ID != id || !bytes.Equal(key.TokenHash, []byte(id)) {
			test.Errorf("使える鍵は %s のはずが %+v、%v でした", id, key, err)
		}
	}
	create(firstID)
	create(secondID) // 使える鍵があるので、何もしない
	expect(firstID)
	if err := db.Exec("UPDATE workload_api_keys SET revoked_at = now()").Error; err != nil {
		test.Fatal(err)
	}
	create(secondID)
	expect(secondID)
}

// TestWorkloadRepository_ListPermissions は、api_permissions の有無を読むことを確かめる。
func TestWorkloadRepository_ListPermissions(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	fixture.InsertTenant(test, db, fixture.ReadyTenantID, "ready", nil)
	fixture.InsertWorkload(test, db, "0190a1b2-0000-7000-8000-0000000000a1", fixture.ReadyTenantID, "api", "long_running", "[]", nil)
	repo := NewWorkloadRepository(db)
	for _, want := range []bool{false, true} {
		records, err := repo.List(test.Context())
		if err != nil || len(records) != 1 || records[0].Spec.HasPermissions != want {
			test.Fatalf("%v のはずが %+v、%v でした", want, records, err)
		}
		if err := db.Exec(`UPDATE specs SET api_permissions = '[{"action":"workload.read","workload":"*"}]'`).Error; err != nil {
			test.Fatal(err)
		}
	}
}
