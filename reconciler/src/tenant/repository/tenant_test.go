//go:build dbtest

package repository

import (
	"testing"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/shared/database"
)

// TestTenantRepository_List は、行を、上限と削除の受け付けごと読めることと、何も書かないことを確かめる。
func TestTenantRepository_List(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	insert := `INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib,
		quota_volume_gib, quota_workloads, delete_requested_at, created_at, updated_at)
		VALUES (?, 'x', ?, ?, 2, 3, 4, 5, ?, ?, '2026-12-22 00:00:00+00')`
	if err := db.Exec(insert, "0190a1b2-0000-7000-8000-000000000001", "t-1", 1000, nil, "2026-12-22 00:00:01+00").Error; err != nil {
		test.Fatal(err)
	}
	if err := db.Exec(insert, "0190a1b2-0000-7000-8000-000000000002", "t-2", 2000, "2026-12-22 01:00:00+00", "2026-12-22 00:00:02+00").Error; err != nil {
		test.Fatal(err)
	}

	tenants, err := NewTenantRepository(db).List(test.Context())
	if err != nil || len(tenants) != 2 {
		test.Fatalf("2 件のはずが %d 件、%v でした", len(tenants), err)
	}
	first, second := tenants[0], tenants[1]
	if first.ID != "0190a1b2-0000-7000-8000-000000000001" || first.DeleteRequested || first.Quota.CPUMillis != 1000 ||
		first.Quota.MemoryMiB != 2 || first.Quota.EphemeralStorageMiB != 3 || first.Quota.VolumeGiB != 4 || first.Quota.Workloads != 5 {
		test.Errorf("1 件目が作った順で、上限を読むはずが %+v でした", first)
	}
	if !second.DeleteRequested || second.Quota.CPUMillis != 2000 {
		test.Errorf("2 件目は削除の受け付けつきのはずが %+v でした", second)
	}
}
