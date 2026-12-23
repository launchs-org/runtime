//go:build dbtest

package repository

import (
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// openTestDB は、使い捨ての DB に接続する。
func openTestDB(test *testing.T) *gorm.DB {
	test.Helper()
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	return db
}

// workloadFixture は、DB と、その上の Workload の repository。
type workloadFixture struct {
	db     *gorm.DB
	repo   *WorkloadRepository
	cipher *secret.Cipher
}

// newWorkloadFixture は、使い捨ての DB に接続する。
func newWorkloadFixture(test *testing.T) *workloadFixture {
	test.Helper()
	db := openTestDB(test)
	return &workloadFixture{db: db, repo: NewWorkloadRepository(db), cipher: newTestCipher(test)}
}

// tenantFixture は、テストで作った Tenant。
type tenantFixture struct{ id sharedmodel.TenantID }

// ID は Tenant の ID を返す。
func (tenant tenantFixture) ID() sharedmodel.TenantID { return tenant.id }

// createTenant は、Workload の数の上限を決めて Tenant を作る。Tenant の機能を使わずに、行を直接入れる。
func (fixture *workloadFixture) createTenant(test *testing.T, workloads int) tenantFixture {
	test.Helper()
	id := sharedmodel.TenantID(uuid.NewString())
	err := fixture.db.Exec(`INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib,
		quota_volume_gib, quota_workloads, created_at, updated_at) VALUES (?, 'org', ?, 2000, 4096, 10240, 50, ?, now(), now())`,
		id.String(), id.Namespace(), workloads).Error
	if err != nil {
		test.Fatal(err)
	}
	return tenantFixture{id: id}
}

// requestTenantDelete は、Tenant の削除を受け付けた印を付ける。
func (fixture *workloadFixture) requestTenantDelete(test *testing.T, tenant tenantFixture) {
	test.Helper()
	if err := fixture.db.Exec("UPDATE tenants SET delete_requested_at = now() WHERE id = ?", tenant.ID().String()).Error; err != nil {
		test.Fatal(err)
	}
}
