//go:build dbtest

package repository

import (
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
)

// routeFixture は、使い捨てのデータベース。Tenant と Workload は、ほかの機能を使わずに、行を直接入れて作る。
type routeFixture struct {
	db *gorm.DB
}

// newFixture は、使い捨てのデータベースを作る。
func newFixture(test *testing.T) *routeFixture {
	test.Helper()
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	return &routeFixture{db: db}
}

// insert は、行を入れる文を実行する。
func (fixture *routeFixture) insert(test *testing.T, statement string, args ...any) {
	test.Helper()
	if err := fixture.db.Exec(statement, args...).Error; err != nil {
		test.Fatal(err)
	}
}

// createTenant は Tenant を作る。
func (fixture *routeFixture) createTenant(test *testing.T) sharedmodel.TenantID {
	test.Helper()
	id := uuid.NewString()
	fixture.insert(test, `INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib,
		quota_volume_gib, quota_workloads, created_at, updated_at) VALUES (?, 'tenant', ?, 1, 1, 1, 1, 10, now(), now())`, id, "t-"+id)
	return sharedmodel.TenantID(id)
}

// createTarget は、http のポート web を持つ Workload を作る。
func (fixture *routeFixture) createTarget(test *testing.T, tenantID sharedmodel.TenantID, name string) sharedmodel.WorkloadID {
	test.Helper()
	id := uuid.NewString()
	err := fixture.db.Transaction(func(tx *gorm.DB) error {
		err := tx.Exec(`INSERT INTO workloads (id, tenant_id, name, type, count, spec_version, restart_generation, generation, created_at, updated_at)
			VALUES (?, ?, ?, 'long_running', 1, 1, 0, 1, now(), now())`, id, tenantID.String(), name).Error
		if err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO specs (workload_id, version, image, image_digest, env, files, ports, cpu_millis, memory_mib, ephemeral_storage_mib,
			stop_grace_seconds, deploy_timeout_seconds, created_at)
			VALUES (?, 1, 'nginx:1.27', 'sha256:aaa', '[]', '[]', '[{"name":"web","port":8080,"protocol":"http"}]', 1, 1, 1, 1, 600, now())`, id).Error
	})
	if err != nil {
		test.Fatal(err)
	}
	return sharedmodel.WorkloadID(id)
}
