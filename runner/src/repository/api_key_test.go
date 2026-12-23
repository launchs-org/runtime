//go:build dbtest

package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

const testAPIKeyID = "0190a1b2-0000-7000-8000-0000000000e1"

// insertAPIKey は、reconciler の代わりに、版 1 の権限と鍵の行を入れる。
func insertAPIKey(test *testing.T, fixture *workloadFixture, id sharedmodel.WorkloadID) {
	test.Helper()
	for _, statement := range []string{
		`UPDATE specs SET api_permissions = '[{"action":"workload.scale","workload":"api"}]' WHERE workload_id = ?`,
		`INSERT INTO workload_api_keys (id, workload_id, spec_version, token_hash, created_at) VALUES ('` + testAPIKeyID + `', ?, 1, '\x01', now())`,
	} {
		if err := fixture.db.Exec(statement, id.String()).Error; err != nil {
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
			fixture := newWorkloadFixture(test)
			tenant := fixture.createTenant(test, 5)
			insertAPIKey(test, fixture, fixture.create(test, tenant.ID(), "scaler").ID())
			if testCase.change != "" {
				if err := fixture.db.Exec(testCase.change).Error; err != nil {
					test.Fatal(err)
				}
			}
			record, err := NewAPIKeyRepository(fixture.db).Find(test.Context(), testAPIKeyID)
			if testCase.change != "" {
				if !errors.Is(err, model.ErrUnauthorized) {
					test.Errorf("ErrUnauthorized のはずが %v でした", err)
				}
				return
			}
			if err != nil || record.ID != testAPIKeyID || record.TenantID != tenant.ID() || len(record.TokenHash) != 1 ||
				len(record.Permissions) != 1 || record.Permissions[0] != (sharedmodel.PermissionRecord{Action: "workload.scale", Workload: "api"}) {
				test.Errorf("鍵の中身が違います: %+v、%v", record, err)
			}
		})
	}
}

// TestAPIKeyRepository_Target は、対象の Tenant と name を返し、無ければ ErrWorkloadNotFound になることを確かめる。
func TestAPIKeyRepository_Target(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 5)
	workload := fixture.create(test, tenant.ID(), "api")
	repo := NewAPIKeyRepository(fixture.db)
	if tenantID, name, err := repo.Target(test.Context(), workload.ID()); err != nil || tenantID != tenant.ID() || name != "api" {
		test.Errorf("Tenant と name のはずが %s、%s、%v でした", tenantID, name, err)
	}
	if _, _, err := repo.Target(test.Context(), "00000000-0000-7000-8000-000000000000"); !errors.Is(err, rule.ErrWorkloadNotFound) {
		test.Errorf("ErrWorkloadNotFound のはずが %v でした", err)
	}
}

// TestAPIKeyRepository_ActiveUnique は、使える鍵が版ごとに1つしか作れず、使えなくした後は作れることを確かめる。
func TestAPIKeyRepository_ActiveUnique(test *testing.T) {
	fixture := newWorkloadFixture(test)
	workload := fixture.create(test, fixture.createTenant(test, 5).ID(), "scaler")
	insertAPIKey(test, fixture, workload.ID())
	insert := func() error {
		return fixture.db.Exec(`INSERT INTO workload_api_keys (id, workload_id, spec_version, token_hash, created_at) VALUES (gen_random_uuid(), ?, 1, '\x02', now())`, workload.ID().String()).Error
	}
	if err := insert(); err == nil {
		test.Error("使える鍵は、版ごとに1つのはずです")
	}
	if err := fixture.db.Exec("UPDATE workload_api_keys SET revoked_at = now()").Error; err != nil {
		test.Fatal(err)
	}
	if err := insert(); err != nil {
		test.Errorf("使えなくした後は作れるはずが %v でした", err)
	}
}

// TestWorkloadRepository_ListNames は、一覧を name で絞り、cursor と組み合わせても、続きが正しいことを確かめる。
func TestWorkloadRepository_ListNames(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 5)
	for index, name := range []string{"api", "db", "web"} {
		workload, record := fixture.build(test, tenant.ID(), name, time.Date(2026, 12, 23, 0, 0, index, 0, time.UTC))
		if err := fixture.repo.Create(test.Context(), workload, record); err != nil {
			test.Fatal(err)
		}
	}
	names := []string{"api", "web", "nothing"}
	first, err := fixture.repo.List(test.Context(), tenant.ID(), nil, 1, names)
	if err != nil || len(first) != 1 || first[0].Name() != "api" {
		test.Fatalf("api のはずが %v、%v でした", first, err)
	}
	cursor := first[0].Cursor()
	if rest, err := fixture.repo.List(test.Context(), tenant.ID(), &cursor, 5, names); err != nil || len(rest) != 1 || rest[0].Name() != "web" {
		test.Errorf("続きは web だけのはずが %v、%v でした", rest, err)
	}
}
