//go:build dbtest

package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/logger/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

const accessRouteID = "0192f3a0-0000-7000-8000-0000000000c1"

// access は、日 dayOffset の正午の、tenant のアクセス1件を返す。
func access(tenant sharedmodel.TenantID, dayOffset int, clientIP string) model.Access {
	return model.Access{
		Time: day(dayOffset).Start().Add(12 * time.Hour), RouteID: accessRouteID, Owner: model.RouteOwner{TenantID: tenant, WorkloadID: workloadA},
		Method: "GET", Host: "app.example.com", Path: `/a"b\c`, Status: 404, Duration: 1500 * time.Microsecond, SentBytes: 7, ClientIP: clientIP,
	}
}

// TestAccessRepository_Insert は、値がそのまま入り、空の接続元は NULL になり、日の表が無ければ見分けられることを確かめる。
func TestAccessRepository_Insert(test *testing.T) {
	_, db := openRepository(test)
	repo := NewAccessRepository(db, 300*time.Millisecond)
	rows := []model.Access{access(tenantA, 0, "203.0.113.9"), access(tenantA, 0, "")}
	if err := repo.InsertAccesses(test.Context(), rows); !errors.Is(err, model.ErrPartitionMissing) {
		test.Fatalf("ErrPartitionMissing のはずが %v でした", err)
	}
	if err := repo.EnsurePartitions(test.Context(), []model.Day{day(0)}); err != nil {
		test.Fatal(err)
	}
	if err := repo.InsertAccesses(test.Context(), rows); err != nil {
		test.Fatal(err)
	}
	var matched, hidden int64
	if err := db.Table("access_logs").Where(`path = ? AND status = 404 AND duration_micros = 1500 AND sent_bytes = 7 AND route_id = ? AND workload_id = ?`,
		`/a"b\c`, accessRouteID, workloadA).Count(&matched).Error; err != nil || matched != 2 {
		test.Errorf("2 行がそのまま入るはずが %d 行でした(%v)", matched, err)
	}
	if err := db.Table("access_logs").Where("client_ip IS NULL").Count(&hidden).Error; err != nil || hidden != 1 {
		test.Errorf("接続元の無い行は 1 行のはずが %d 行でした(%v)", hidden, err)
	}
}

// TestAccessRepository_Maintenance は、消えた Tenant の行の片付けと、日の一覧と削除が、access_logs だけに効くことを確かめる。
func TestAccessRepository_Maintenance(test *testing.T) {
	logs, db := openRepository(test)
	repo := NewAccessRepository(db, 300*time.Millisecond)
	for _, table := range []*PartitionedTable{logs.PartitionedTable, repo.PartitionedTable} {
		if err := table.EnsurePartitions(test.Context(), []model.Day{day(-9), day(0)}); err != nil {
			test.Fatal(err)
		}
	}
	if err := repo.InsertAccesses(test.Context(), []model.Access{access(tenantA, 0, ""), access(tenantB, 0, "")}); err != nil {
		test.Fatal(err)
	}
	orphans, err := repo.OrphanedTenants(test.Context())
	if err != nil || len(orphans) != 2 {
		test.Fatalf("tenants に無い 2 つのはずが %v %v でした", orphans, err)
	}
	if deleted, err := repo.DeleteTenantLogs(test.Context(), tenantA, 10); err != nil || deleted != 1 {
		test.Errorf("1 行消すはずが %d %v でした", deleted, err)
	}
	if dropped, err := repo.DropPartition(test.Context(), day(-9)); err != nil || !dropped {
		test.Errorf("古い日を捨てるはずが %v %v でした", dropped, err)
	}
	accessDays, accessErr := repo.ListPartitions(test.Context())
	logDays, logErr := logs.ListPartitions(test.Context())
	if accessErr != nil || logErr != nil || len(accessDays) != 1 || len(logDays) != 2 {
		test.Errorf("access_logs だけから 1 日減るはずが %v %v(%v %v)でした", accessDays, logDays, accessErr, logErr)
	}
}

// TestAccessRepository_RouteOwners は、ある Route の持ち主だけを返すことを確かめる。
func TestAccessRepository_RouteOwners(test *testing.T) {
	_, db := openRepository(test)
	statements := []string{
		`INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib, quota_volume_gib, quota_workloads, created_at, updated_at)
			VALUES ('` + tenantA + `', 'tenant', 't-` + tenantA + `', 1, 1, 1, 1, 10, now(), now())`,
		`WITH created AS (INSERT INTO workloads (id, tenant_id, name, type, count, spec_version, restart_generation, generation, created_at, updated_at)
			VALUES ('` + workloadA + `', '` + tenantA + `', 'web', 'long_running', 1, 1, 0, 1, now(), now()) RETURNING id)
			INSERT INTO specs (workload_id, version, image, image_digest, env, files, ports, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, deploy_timeout_seconds, created_at)
			SELECT id, 1, 'nginx:1.27', 'sha256:aaa', '[]', '[]', '[]', 1, 1, 1, 1, 600, now() FROM created`,
		`INSERT INTO routes (id, tenant_id, host, path, workload_id, port, generation, created_at, updated_at)
			VALUES ('` + accessRouteID + `', '` + tenantA + `', 'app.example.com', '/', '` + workloadA + `', 'web', 1, now(), now())`,
	}
	for _, statement := range statements {
		if err := db.Exec(statement).Error; err != nil {
			test.Fatal(err)
		}
	}
	owners, err := NewAccessRepository(db, time.Second).RouteOwners(test.Context(), []sharedmodel.RouteID{accessRouteID, workloadB})
	if err != nil || len(owners) != 1 || owners[accessRouteID] != (model.RouteOwner{TenantID: tenantA, WorkloadID: workloadA}) {
		test.Errorf("ある Route の持ち主だけのはずが %v %v でした", owners, err)
	}
}
