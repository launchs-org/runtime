//go:build dbtest

// Package fixture は、watcher の DB のテストの土台(runner が書いたのと同じ形の行)を持つ。テストだけが使う。
// どの機能の表も Tenant と Workload の行を参照するので、機能ごとに写さず、1か所に置く。
package fixture

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TenantID は、テストで使う Tenant の ID。
const TenantID = sharedmodel.TenantID("0190a1b2-0000-7000-8000-000000000001")

// OpenWithTenant は、使い捨ての DB に接続し、runner が書いたのと同じ形の Tenant の行を1つ入れる。
func OpenWithTenant(test *testing.T, deleteRequested bool) *gorm.DB {
	test.Helper()
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	deleteRequestedAt := any(nil)
	if deleteRequested {
		deleteRequestedAt = time.Now()
	}
	err = db.Exec(`INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib,
		quota_volume_gib, quota_workloads, delete_requested_at, created_at, updated_at)
		VALUES (?, 'org-1', ?, 1, 2, 3, 4, 5, ?, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`,
		TenantID.String(), TenantID.Namespace(), deleteRequestedAt).Error
	if err != nil {
		test.Fatal(err)
	}
	return db
}

const (
	// WorkloadOne は、通常の Workload の ID。
	WorkloadOne = sharedmodel.WorkloadID("0190a1b2-0000-7000-8000-0000000000a1")
	// WorkloadTwo は、削除を受け付けた Workload の ID。
	WorkloadTwo = sharedmodel.WorkloadID("0190a1b2-0000-7000-8000-0000000000a2")
)

// OpenWithWorkloads は、Tenant と、runner が書いたのと同じ形の Workload の行(v1 の Spec つき)を入れた DB を返す。
// 1つ目は通常、2つ目は削除を受け付けたもの。
func OpenWithWorkloads(test *testing.T) *gorm.DB {
	test.Helper()
	db := OpenWithTenant(test, false)
	for _, row := range []struct {
		id                sharedmodel.WorkloadID
		name              string
		deleteRequestedAt any
	}{{WorkloadOne, "one", nil}, {WorkloadTwo, "two", "2026-12-22 01:00:00+00"}} {
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec(`INSERT INTO workloads (id, tenant_id, name, type, count, spec_version, restart_generation, generation, delete_requested_at, created_at, updated_at)
				VALUES (?, ?, ?, 'long_running', 2, 1, 0, 7, ?, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`,
				row.id.String(), TenantID.String(), row.name, row.deleteRequestedAt).Error; err != nil {
				return err
			}
			return tx.Exec(`INSERT INTO specs (workload_id, version, image, image_digest, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds,
				deploy_timeout_seconds, created_at) VALUES (?, 1, 'nginx', 'nginx@sha256:aa', 250, 256, 1024, 30, 300, '2026-12-22 00:00:00+00')`, row.id.String()).Error
		})
		if err != nil {
			test.Fatal(err)
		}
	}
	return db
}

// RouteID は、InsertRoute が入れる Route の ID。
const RouteID = "0190a1b2-0000-7000-8000-0000000000d1"

// InsertRoute は、Workload に向いた Route の行(世代 3)を入れる。
func InsertRoute(test *testing.T, db *gorm.DB, workloadID sharedmodel.WorkloadID) {
	test.Helper()
	err := db.Exec(`INSERT INTO routes (id, tenant_id, host, path, workload_id, port, generation, created_at, updated_at)
		VALUES (?, ?, 'a.example.com', '/', ?, 'http', 3, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`, RouteID, TenantID.String(), workloadID.String()).Error
	if err != nil {
		test.Fatal(err)
	}
}
