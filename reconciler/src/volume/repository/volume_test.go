//go:build dbtest

package repository

import (
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/shared/database"
)

// TestVolumeRepository_List は、Tenant の状態つきで読むことと、削除中は作らないことを確かめる。
func TestVolumeRepository_List(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	fixture.InsertTenant(test, db, fixture.ReadyTenantID, "ready", nil)
	const live, going = "0190a1b2-0000-7000-8000-0000000000c1", "0190a1b2-0000-7000-8000-0000000000c2"
	for index, row := range []struct {
		id      string
		deleted any
	}{{live, nil}, {going, "2026-12-22 01:00:00+00"}} {
		err := db.Exec(`INSERT INTO volumes (id, tenant_id, name, size_gib, shared, delete_requested_at, created_at, updated_at)
			VALUES (?, ?, ?, 3, true, ?, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`, row.id, fixture.ReadyTenantID, []string{"a", "b"}[index], row.deleted).Error
		if err != nil {
			test.Fatal(err)
		}
	}
	repo := NewVolumeRepository(db)
	volumes, err := repo.List(test.Context())
	if err != nil || len(volumes) != 2 || !volumes[0].TenantReady || !volumes[0].Shared || volumes[0].SizeGiB != 3 || !volumes[1].DeleteRequested {
		test.Fatalf("2件が読めるはずが %+v、%v でした", volumes, err)
	}
	for id, want := range map[string]bool{live: true, going: false} {
		if got, err := repo.Wanted(test.Context(), volumes[0].ID); err != nil || !got {
			test.Fatal(got, err)
		}
		for _, volume := range volumes {
			if volume.ID.String() != id {
				continue
			}
			if got, err := repo.Wanted(test.Context(), volume.ID); err != nil || got != want {
				test.Errorf("%s は %v のはずが %v、%v でした", id, want, got, err)
			}
		}
	}
}
