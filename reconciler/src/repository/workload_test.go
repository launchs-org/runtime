//go:build dbtest

package repository

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/reconciler/model"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
)

const (
	readyTenantID    = "0190a1b2-0000-7000-8000-000000000001"
	creatingTenantID = "0190a1b2-0000-7000-8000-000000000002"
	deletingTenantID = "0190a1b2-0000-7000-8000-000000000003"
)

// insertTenant は、状態の決まった Tenant の行を入れる。
func insertTenant(test *testing.T, db *gorm.DB, id string, status any, deleteRequestedAt any) {
	test.Helper()
	err := db.Exec(`INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib,
		quota_volume_gib, quota_workloads, delete_requested_at, status, created_at, updated_at)
		VALUES (?, 'x', ?, 1, 2, 3, 4, 5, ?, ?, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`,
		id, "t-"+id, deleteRequestedAt, status).Error
	if err != nil {
		test.Fatal(err)
	}
}

// insertWorkload は、Workload と v1 の Spec を同じトランザクションで入れる(specs への外部キーは、コミットで確かめられる)。
func insertWorkload(test *testing.T, db *gorm.DB, id, tenantID, name, workloadType, envJSON string, deleteRequestedAt any) {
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

// TestWorkloadRepository_List は、Spec と Tenant の状態を結合して読めることと、job を読まないこと、壊れた Spec が他を巻き込まないことを確かめる。
func TestWorkloadRepository_List(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	insertTenant(test, db, readyTenantID, "ready", nil)
	insertTenant(test, db, creatingTenantID, nil, nil)
	insertTenant(test, db, deletingTenantID, "ready", "2026-12-22 01:00:00+00")
	const good = `[{"name":"A","value":"1"},{"name":"S","secret":true,"ciphertext":"x","key_id":"k"}]`
	insertWorkload(test, db, "0190a1b2-0000-7000-8000-0000000000a1", readyTenantID, "ok", "long_running", good, nil)
	insertWorkload(test, db, "0190a1b2-0000-7000-8000-0000000000a2", creatingTenantID, "waiting", "long_running", good, nil)
	insertWorkload(test, db, "0190a1b2-0000-7000-8000-0000000000a3", readyTenantID, "going", "long_running", good, "2026-12-22 02:00:00+00")
	insertWorkload(test, db, "0190a1b2-0000-7000-8000-0000000000a4", deletingTenantID, "tenantgone", "long_running", good, nil)
	insertWorkload(test, db, "0190a1b2-0000-7000-8000-0000000000a5", readyTenantID, "broken", "long_running", `{"not":"an array"}`, nil)
	insertWorkload(test, db, "0190a1b2-0000-7000-8000-0000000000a6", readyTenantID, "batch", "job", good, nil)

	records, err := NewWorkloadRepository(db).List(test.Context())
	if err != nil {
		test.Fatal(err)
	}
	if len(records) != 5 {
		test.Fatalf("job を除いて 5 件のはずが %d 件でした", len(records))
	}
	byName := map[string]int{}
	for index, record := range records {
		byName[record.Name] = index
	}
	ok := records[byName["ok"]]
	if !ok.TenantReady || ok.TenantDeleting || ok.DeleteRequested || ok.Count != 2 || ok.SpecVersion != 1 || ok.Spec == nil {
		test.Fatalf("ready の Tenant の Workload のはずが %+v でした", ok)
	}
	if ok.Spec.ImageDigest != "docker.io/library/nginx@sha256:aa" || len(ok.Spec.Command) != 1 || ok.Spec.Args != nil ||
		len(ok.Spec.Env) != 2 || !ok.Spec.Env[1].Secret || ok.Spec.Env[1].Ciphertext != "x" || ok.Spec.Env[1].KeyID != "k" ||
		ok.Spec.Env[0].Value == nil || *ok.Spec.Env[0].Value != "1" || *ok.Spec.Files[0].Content != "body" ||
		ok.Spec.Ports[0].Port != 80 || ok.Spec.CPUMillis != 250 || ok.Spec.MemoryMiB != 256 || ok.Spec.EphemeralStorageMiB != 1024 ||
		ok.Spec.StopGraceSeconds != 30 || ok.Spec.DeployTimeoutSeconds != 300 || !ok.Spec.CreatedAt.Equal(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)) || ok.Generation != 1 {
		test.Errorf("Spec を読むはずが %+v でした", ok.Spec)
	}
	if records[byName["waiting"]].TenantReady || !records[byName["going"]].DeleteRequested || !records[byName["tenantgone"]].TenantDeleting {
		test.Error("Tenant の状態と削除の受け付けを読むはずです")
	}
	broken := records[byName["broken"]]
	if broken.Spec != nil || broken.SpecError == nil {
		test.Errorf("壊れた Spec は、その Workload だけの失敗になるはずが %+v でした", broken)
	}
}

// TestWorkloadRepository_ListHealthCheck は、health_check と restart_generation を読めることと、省いたヘルスチェック(NULL)が nil になることを確かめる。
func TestWorkloadRepository_ListHealthCheck(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	insertTenant(test, db, readyTenantID, "ready", nil)
	const env = `[]`
	insertWorkload(test, db, "0190a1b2-0000-7000-8000-0000000000b1", readyTenantID, "plain", "long_running", env, nil)
	insertWorkload(test, db, "0190a1b2-0000-7000-8000-0000000000b2", readyTenantID, "checked", "long_running", env, nil)
	if err := db.Exec(`UPDATE specs SET health_check = '{"readiness":{"type":"http","port":"http","path":"/r","initial_delay_seconds":1,"period_seconds":2,"timeout_seconds":3,"failure_threshold":4}}'::jsonb WHERE workload_id = ?`,
		"0190a1b2-0000-7000-8000-0000000000b2").Error; err != nil {
		test.Fatal(err)
	}
	if err := db.Exec(`UPDATE workloads SET restart_generation = 7 WHERE id = ?`, "0190a1b2-0000-7000-8000-0000000000b2").Error; err != nil {
		test.Fatal(err)
	}
	records, err := NewWorkloadRepository(db).List(test.Context())
	if err != nil || len(records) != 2 {
		test.Fatalf("2 件のはずが %d 件、%v でした", len(records), err)
	}
	byName := map[string]model.WorkloadRecord{records[0].Name: records[0], records[1].Name: records[1]}
	if byName["plain"].Spec.HealthCheck != nil || byName["plain"].RestartGen != 0 {
		test.Errorf("省いたヘルスチェックは nil、再起動 0 のはずが %+v でした", byName["plain"])
	}
	probe := byName["checked"].Spec.HealthCheck
	if probe == nil || probe.Readiness == nil || probe.Readiness.Path != "/r" || probe.Readiness.FailureThreshold != 4 || probe.Liveness != nil || byName["checked"].RestartGen != 7 {
		test.Errorf("readiness と再起動 7 が読めるはずが %+v でした", byName["checked"])
	}
}

// TestWorkloadRepository_Wanted は、作る前と置き換える前の確認が、行の消去、Workload と Tenant の削除の受け付け、generation の違いで false になることを確かめる。
func TestWorkloadRepository_Wanted(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	insertTenant(test, db, readyTenantID, "ready", nil)
	insertTenant(test, db, deletingTenantID, "ready", "2026-12-22 01:00:00+00")
	insertWorkload(test, db, "0190a1b2-0000-7000-8000-0000000000a1", readyTenantID, "ok", "long_running", "[]", nil)
	insertWorkload(test, db, "0190a1b2-0000-7000-8000-0000000000a2", readyTenantID, "going", "long_running", "[]", "2026-12-22 02:00:00+00")
	insertWorkload(test, db, "0190a1b2-0000-7000-8000-0000000000a3", deletingTenantID, "tenantgone", "long_running", "[]", nil)

	repo := NewWorkloadRepository(db)
	cases := []struct {
		name       string
		id         string
		generation int64
		want       bool
	}{
		{"行があり、削除中でなく、generation が同じなら true", "0190a1b2-0000-7000-8000-0000000000a1", 1, true},
		{"generation が進んでいれば false(巻き戻しなどで、判断に使った行ではなくなった)", "0190a1b2-0000-7000-8000-0000000000a1", 0, false},
		{"Workload が削除中なら false", "0190a1b2-0000-7000-8000-0000000000a2", 1, false},
		{"Tenant が削除中なら false", "0190a1b2-0000-7000-8000-0000000000a3", 1, false},
		{"行が消えていれば false", "0190a1b2-0000-7000-8000-0000000000ff", 1, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			got, err := repo.Wanted(test.Context(), sharedmodel.WorkloadID(testCase.id), testCase.generation)
			if err != nil || got != testCase.want {
				test.Errorf("%v のはずが %v、%v でした", testCase.want, got, err)
			}
		})
	}
}

// TestWorkloadRepository_ListTenantCreating は、status が creating の Tenant(と NULL)の Workload を、反映の対象にしないことを確かめる。
func TestWorkloadRepository_ListTenantCreating(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	insertTenant(test, db, readyTenantID, "creating", nil)
	insertTenant(test, db, creatingTenantID, nil, nil)
	insertWorkload(test, db, "0190a1b2-0000-7000-8000-0000000000a1", readyTenantID, "explicit", "long_running", "[]", nil)
	insertWorkload(test, db, "0190a1b2-0000-7000-8000-0000000000a2", creatingTenantID, "null", "long_running", "[]", nil)
	records, err := NewWorkloadRepository(db).List(test.Context())
	if err != nil {
		test.Fatal(err)
	}
	for _, record := range records {
		if record.TenantReady || record.Action() != model.WorkloadSkip {
			test.Errorf("ready でない Tenant の Workload は、反映しない(Skip)はずが %+v でした", record)
		}
	}
}

// TestWorkloadRepository_ListCurrentVersion は、版が2つある Workload で、今の版(spec_version)の Spec を読むことを確かめる。
func TestWorkloadRepository_ListCurrentVersion(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	insertTenant(test, db, readyTenantID, "ready", nil)
	const id = "0190a1b2-0000-7000-8000-0000000000a1"
	insertWorkload(test, db, id, readyTenantID, "web", "long_running", "[]", nil)
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`INSERT INTO specs (workload_id, version, image, image_digest, env, files, ports, cpu_millis, memory_mib,
			ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at)
			VALUES (?, 2, 'nginx:2', 'docker.io/library/nginx@sha256:bb', '[]'::jsonb, '[]'::jsonb, '[]'::jsonb, 500, 512, 2048, 30, 300, '2026-12-22 00:00:00+00')`, id).Error; err != nil {
			return err
		}
		return tx.Exec(`UPDATE workloads SET spec_version = 2 WHERE id = ?`, id).Error
	})
	if err != nil {
		test.Fatal(err)
	}
	records, err := NewWorkloadRepository(db).List(test.Context())
	if err != nil || len(records) != 1 {
		test.Fatalf("1 件のはずが %d 件、%v でした", len(records), err)
	}
	if records[0].SpecVersion != 2 || records[0].Spec == nil || records[0].Spec.ImageDigest != "docker.io/library/nginx@sha256:bb" || records[0].Spec.CPUMillis != 500 {
		test.Errorf("今の版(2)の Spec を読むはずが %+v でした", records[0].Spec)
	}
}
