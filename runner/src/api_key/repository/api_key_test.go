//go:build dbtest

package repository

import (
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/runner/base/auth"
	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
)

const testAPIKeyID = "0190a1b2-0000-7000-8000-0000000000e1"

// testTenantID は、鍵を持つ Workload の Tenant。
const testTenantID = sharedmodel.TenantID("0190a1b2-0000-7000-8000-0000000000c1")

// newWorkloadRow は、使い捨てのデータベースに、name が api の Workload を1つ作る。ほかの機能を使わずに、行を直接入れる。
func newWorkloadRow(test *testing.T) (*gorm.DB, sharedmodel.WorkloadID) {
	test.Helper()
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	const id = "0190a1b2-0000-7000-8000-0000000000d1"
	err = db.Transaction(func(tx *gorm.DB) error {
		for _, statement := range []string{
			`INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib, quota_volume_gib, quota_workloads, created_at, updated_at)
				VALUES ('` + testTenantID.String() + `', 'tenant', 't-aa', 1, 1, 1, 1, 1, now(), now())`,
			`INSERT INTO workloads (id, tenant_id, name, type, count, spec_version, restart_generation, generation, created_at, updated_at)
				VALUES ('` + id + `', '` + testTenantID.String() + `', 'api', 'long_running', 1, 1, 0, 1, now(), now())`,
			`INSERT INTO specs (workload_id, version, image, image_digest, env, files, ports, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at)
				VALUES ('` + id + `', 1, 'nginx:1.27', 'sha256:aaa', '[]', '[]', '[]', 1, 1, 1, 1, 600, now())`,
		} {
			if err := tx.Exec(statement).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		test.Fatal(err)
	}
	return db, id
}

// insertAPIKey は、reconciler の代わりに、版 1 の権限と鍵の行を入れる。
func insertAPIKey(test *testing.T, db *gorm.DB, id sharedmodel.WorkloadID) {
	test.Helper()
	for _, statement := range []string{
		`UPDATE specs SET api_permissions = '[{"action":"workload.scale","workload":"api"}]' WHERE workload_id = ?`,
		`INSERT INTO workload_api_keys (id, workload_id, spec_version, token_hash, created_at) VALUES ('` + testAPIKeyID + `', ?, 1, '\x01', now())`,
	} {
		if err := db.Exec(statement, id.String()).Error; err != nil {
			test.Fatal(err)
		}
	}
}

// TestAPIKeyRepository_Find は、使える鍵の権限と Tenant を返し、使えない状態では ErrUnauthorized になることを確かめる。
func TestAPIKeyRepository_Find(test *testing.T) {
	cases := []struct {
		name   string
		change string // 空なら使える
	}{
		{"使える", ""},
		{"使えなくした", "UPDATE workload_api_keys SET revoked_at = now()"},
		{"Workload が削除中", "UPDATE workloads SET delete_requested_at = now()"},
		{"Tenant が削除中", "UPDATE tenants SET delete_requested_at = now()"},
		{"終わった job", "UPDATE workloads SET finished_at = now()"},
		{"Workload が無い", "DELETE FROM workloads"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			db, workloadID := newWorkloadRow(test)
			insertAPIKey(test, db, workloadID)
			if testCase.change != "" {
				if err := db.Exec(testCase.change).Error; err != nil {
					test.Fatal(err)
				}
			}
			record, err := NewAPIKeyRepository(db).Find(test.Context(), testAPIKeyID)
			if testCase.change != "" {
				if !errors.Is(err, auth.ErrUnauthorized) {
					test.Errorf("ErrUnauthorized のはずが %v でした", err)
				}
				return
			}
			if err != nil || record.ID != testAPIKeyID || record.TenantID != testTenantID || len(record.TokenHash) != 1 ||
				len(record.Permissions) != 1 || record.Permissions[0] != (sharedmodel.PermissionRecord{Action: "workload.scale", Workload: "api"}) {
				test.Errorf("鍵の中身が違います: %+v、%v", record, err)
			}
		})
	}
}

// TestAPIKeyRepository_Target は、対象の Tenant と name を返し、無ければ ErrWorkloadNotFound になることを確かめる。
func TestAPIKeyRepository_Target(test *testing.T) {
	db, workloadID := newWorkloadRow(test)
	repo := NewAPIKeyRepository(db)
	if tenantID, name, err := repo.Target(test.Context(), workloadID); err != nil || tenantID != testTenantID || name != "api" {
		test.Errorf("Tenant と name のはずが %s、%s、%v でした", tenantID, name, err)
	}
	if _, _, err := repo.Target(test.Context(), "00000000-0000-7000-8000-000000000000"); !errors.Is(err, rule.ErrWorkloadNotFound) {
		test.Errorf("ErrWorkloadNotFound のはずが %v でした", err)
	}
}

// TestAPIKeyRepository_ActiveUnique は、使える鍵が版ごとに1つしか作れず、使えなくした後は作れることを確かめる。
func TestAPIKeyRepository_ActiveUnique(test *testing.T) {
	db, workloadID := newWorkloadRow(test)
	insertAPIKey(test, db, workloadID)
	insert := func() error {
		return db.Exec(`INSERT INTO workload_api_keys (id, workload_id, spec_version, token_hash, created_at) VALUES (gen_random_uuid(), ?, 1, '\x02', now())`, workloadID.String()).Error
	}
	if err := insert(); err == nil {
		test.Error("使える鍵は、版ごとに1つのはずです")
	}
	if err := db.Exec("UPDATE workload_api_keys SET revoked_at = now()").Error; err != nil {
		test.Fatal(err)
	}
	if err := insert(); err != nil {
		test.Errorf("使えなくした後は作れるはずが %v でした", err)
	}
}
