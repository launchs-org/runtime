//go:build dbtest

package fixture

import (
	"testing"

	"gorm.io/gorm"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/shared/database"
)

const (
	// ReadyTenantID は、ready の Tenant の ID。
	ReadyTenantID = "0190a1b2-0000-7000-8000-000000000001"
	// CreatingTenantID は、まだ用意できていない Tenant の ID。
	CreatingTenantID = "0190a1b2-0000-7000-8000-000000000002"
	// DeletingTenantID は、削除を受け付けた Tenant の ID。
	DeletingTenantID = "0190a1b2-0000-7000-8000-000000000003"
)

// InsertTenant は、状態の決まった Tenant の行を入れる。
func InsertTenant(test *testing.T, db *gorm.DB, id string, status any, deleteRequestedAt any) {
	test.Helper()
	err := db.Exec(`INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib,
		quota_volume_gib, quota_workloads, delete_requested_at, status, created_at, updated_at)
		VALUES (?, 'x', ?, 1, 2, 3, 4, 5, ?, ?, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`,
		id, "t-"+id, deleteRequestedAt, status).Error
	if err != nil {
		test.Fatal(err)
	}
}

// InsertWorkload は、Workload と v1 の Spec を同じトランザクションで入れる(specs への外部キーは、コミットで確かめられる)。
func InsertWorkload(test *testing.T, db *gorm.DB, id, tenantID, name, workloadType, envJSON string, deleteRequestedAt any) {
	test.Helper()
	err := db.Transaction(func(tx *gorm.DB) error {
		count, restart := any(2), any(0)
		if workloadType == "job" {
			count, restart = nil, nil
		}
		if err := tx.Exec(`INSERT INTO workloads (id, tenant_id, name, type, count, spec_version, restart_generation, delete_requested_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, 1, ?, ?, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`, id, tenantID, name, workloadType, count, restart, deleteRequestedAt).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO specs (workload_id, version, image, image_digest, command, args, env, files, ports, cpu_millis, memory_mib,
			ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at)
			VALUES (?, 1, 'nginx:1', 'docker.io/library/nginx@sha256:aa', '["sh"]', NULL, ?::jsonb,
			'[{"path":"/a","content":"body"}]', '[{"name":"http","port":80,"protocol":"http"}]', 250, 256, 1024, 30, 300, '2026-12-22 00:00:00+00')`,
			id, envJSON).Error
	})
	if err != nil {
		test.Fatal(err)
	}
}

// VersionedWorkloadID は、OpenWithVersions が入れる Workload の ID。
const VersionedWorkloadID = "0190a1b2-0000-7000-8000-0000000000a1"

// OpenWithVersions は、v1 から v5 まであり、今の版が v5 で、反映が終わっている Workload を入れた DB を返す。
func OpenWithVersions(test *testing.T) *gorm.DB {
	test.Helper()
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	InsertTenant(test, db, ReadyTenantID, "ready", nil)
	InsertWorkload(test, db, VersionedWorkloadID, ReadyTenantID, "web", "long_running", `[{"name":"A","value":"1"}]`, nil)
	ExecAll(test, db, `INSERT INTO specs (workload_id, version, image, image_digest, env, files, ports, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at)
		SELECT workload_id, number, image, image_digest, env, files, ports, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at FROM specs, generate_series(2, 5) number`,
		"UPDATE workloads SET spec_version = 5, settled_generation = generation")
	return db
}

// ExecAll は、SQL を順に実行する。
func ExecAll(test *testing.T, db *gorm.DB, statements ...string) {
	test.Helper()
	for _, statement := range statements {
		if err := db.Exec(statement).Error; err != nil {
			test.Fatal(err)
		}
	}
}
