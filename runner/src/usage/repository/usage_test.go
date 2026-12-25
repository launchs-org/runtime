//go:build dbtest

package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/usage/model"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
)

// 使用量を持つ Workload と、混ざってはいけない別の Workload。
const (
	ownWorkload   = sharedmodel.WorkloadID("01997a3e-0000-7000-8000-0000000000b1")
	otherWorkload = sharedmodel.WorkloadID("01997a3e-0000-7000-8000-0000000000b2")
)

// TestUsageRepository_Read は、Instance ごとの平均を足すこと、ほかの Workload と範囲の外が混ざらないこと、2 つの表の読み分け、今の版の割り当てを確かめる。
func TestUsageRepository_Read(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	for _, statement := range []string{
		`ALTER TABLE usage_samples DROP CONSTRAINT usage_samples_workload_id_fkey`,
		`ALTER TABLE usage_minutes DROP CONSTRAINT usage_minutes_workload_id_fkey`,
		`INSERT INTO usage_samples (workload_id, instance, time, cpu_micros, memory_bytes, received_bytes) VALUES
			('` + ownWorkload.String() + `', 'a', '2026-12-25 00:00:05+00', 100, 10, 1),
			('` + ownWorkload.String() + `', 'a', '2026-12-25 00:00:20+00', 300, 30, 2),
			('` + ownWorkload.String() + `', 'b', '2026-12-25 00:00:10+00', 1000, 100, NULL),
			('` + ownWorkload.String() + `', 'a', '2026-12-25 00:00:30+00', 7, 7, 7),
			('` + ownWorkload.String() + `', 'a', '2026-12-25 00:01:00+00', 9, 9, 9),
			('` + otherWorkload.String() + `', 'x', '2026-12-25 00:00:10+00', 5000, 5000, 5000)`,
		`INSERT INTO usage_minutes (workload_id, instance, time, cpu_micros_avg, cpu_micros_max, memory_bytes_avg, memory_bytes_max)
			VALUES ('` + ownWorkload.String() + `', 'a', '2026-12-25 00:00:00+00', 1, 2, 3, 4)`,
		`INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib, quota_volume_gib, quota_workloads, created_at, updated_at)
			VALUES ('01997a3e-0000-7000-8000-0000000000a1', 'org', 't-01997a3e-0000-7000-8000-0000000000a1', 1, 1, 1, 1, 1, now(), now())`,
		`WITH created AS (INSERT INTO workloads (id, tenant_id, name, type, count, spec_version, restart_generation, generation, created_at, updated_at)
				VALUES ('` + ownWorkload.String() + `', '01997a3e-0000-7000-8000-0000000000a1', 'web', 'long_running', 1, 2, 0, 1, now(), now()) RETURNING id)
			INSERT INTO specs (workload_id, version, image, image_digest, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds, created_at)
			SELECT id, version, 'i', 'i', version * 100, version * 128, 1, 1, now() FROM created, generate_series(1, 2) version`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			test.Fatal(err)
		}
	}
	repo := NewUsageRepository(db)
	start := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	query := model.Query{WorkloadID: ownWorkload, Since: start, Until: start.Add(time.Minute), Slot: 30 * time.Second, Step: 30 * time.Second}
	points, err := repo.Points(test.Context(), query)
	if err != nil || len(points) != 2 {
		test.Fatalf("2 つの点のはずが %+v、%v でした", points, err)
	}
	first, second := points[0], points[1]
	if !first.Time.Equal(start) || first.Instances != 2 || first.CPUMicrosAvg != 1200 || first.CPUMicrosMax != 1300 || first.MemoryAvg != 120 || first.MemoryMax != 130 ||
		first.ReceivedBytes == nil || *first.ReceivedBytes != 3 || first.SentBytes != nil {
		test.Errorf("a の平均 200 と b の 1000 を足すはずが %+v でした", first)
	}
	if !second.Time.Equal(start.Add(30*time.Second)) || second.Instances != 1 || second.CPUMicrosAvg != 7 {
		test.Errorf("次の点が違います: %+v", second)
	}
	query.Step = time.Minute
	if points, err = repo.Points(test.Context(), query); err != nil || len(points) != 1 || points[0].CPUMicrosAvg != 604 || points[0].CPUMicrosMax != 1300 || *points[0].ReceivedBytes != 10 {
		test.Errorf("枠ごとの合計(1200 と 7)の平均 604 と最大 1300 のはずが %+v、%v でした", points, err)
	}
	query.Minutes, query.Slot = true, time.Minute
	if points, err = repo.Points(test.Context(), query); err != nil || len(points) != 1 || points[0].CPUMicrosAvg != 1 || points[0].MemoryMax != 4 {
		test.Errorf("まとめから読むはずが %+v、%v でした", points, err)
	}

	if resources, err := repo.Resources(test.Context(), ownWorkload); err != nil || resources != (model.Resources{CPUMillis: 200, MemoryMiB: 256}) {
		test.Errorf("今の版(2)の割り当てのはずが %+v、%v でした", resources, err)
	}
	if _, err := repo.Resources(test.Context(), otherWorkload); !errors.Is(err, rule.ErrWorkloadNotFound) {
		test.Errorf("無い Workload は ErrWorkloadNotFound のはずが %v でした", err)
	}
}
