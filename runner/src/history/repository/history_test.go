//go:build dbtest

package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/history/model"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
)

// 履歴を持つ Workload と、混ざってはいけない別の Workload。
const (
	ownWorkload   = sharedmodel.WorkloadID("01997a3e-0000-7000-8000-0000000000b1")
	otherWorkload = sharedmodel.WorkloadID("01997a3e-0000-7000-8000-0000000000b2")
)

// TestHistoryRepository_List は、ほかの Workload の行を混ぜず、同じ時刻の行があっても、抜けも重複も無く新しい順にたどれることを確かめる。
func TestHistoryRepository_List(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	for _, statement := range []string{
		// Workload の行を作らずに確かめるため、外部キーを外す
		`ALTER TABLE workload_events DROP CONSTRAINT workload_events_workload_id_fkey`,
		`ALTER TABLE instance_exits DROP CONSTRAINT instance_exits_workload_id_fkey`,
		// 2 行ずつ同じ時刻にする
		`INSERT INTO workload_events (workload_id, time, status, ready_count, count, spec_version, reasons)
			SELECT '` + ownWorkload.String() + `', '2026-12-23 00:00:00+00'::timestamptz + make_interval(secs => step / 2), 'running', step, 9, 4, '[{"code":"evicted","message":"m"}]' FROM generate_series(1, 5) step`,
		`INSERT INTO instance_exits (workload_id, finished_at, instance, spec_version, exit_code, reason)
			SELECT '` + ownWorkload.String() + `', '2026-12-23 00:00:00+00'::timestamptz + make_interval(secs => step / 2), 'pod-' || step, 4, step, 'failed' FROM generate_series(1, 5) step`,
		`INSERT INTO workload_events (workload_id, time, status, ready_count, spec_version, reasons) VALUES ('` + otherWorkload.String() + `', now(), 'stopped', 0, 1, '[]')`,
		`INSERT INTO instance_exits (workload_id, finished_at, instance, spec_version, reason) VALUES ('` + otherWorkload.String() + `', now(), 'other', 1, 'unknown')`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			test.Fatal(err)
		}
	}
	repo := NewHistoryRepository(db)
	events, err := repo.ListEvents(test.Context(), model.HistoryQuery{WorkloadID: ownWorkload, Limit: 1})
	if err != nil || len(events) != 2 {
		test.Fatalf("Limit より 1 件多い 2 件のはずが %d 件、%v でした", len(events), err)
	}
	if first := events[0]; first.ReadyCount != 5 || *first.Count != 9 || first.SpecVersion != 4 || first.PreviousStatus != nil || first.RestartGeneration != nil ||
		string(first.Reasons) != `[{"code": "evicted", "message": "m"}]` || !first.Time.Equal(time.Date(2026, 12, 23, 0, 0, 2, 0, time.UTC)) {
		test.Errorf("一番新しい行のはずが %+v でした", first)
	}

	query := model.HistoryQuery{WorkloadID: ownWorkload, Limit: 1}
	for want := 5; want >= 1; want-- {
		events, eventErr := repo.ListEvents(test.Context(), query)
		exits, exitErr := repo.ListExits(test.Context(), query)
		if eventErr != nil || exitErr != nil || len(events) == 0 || len(exits) == 0 {
			test.Fatalf("%d 番目が読めるはずが %v、%v でした", want, eventErr, exitErr)
		}
		if events[0].ReadyCount != want || *exits[0].ExitCode != want || events[0].ID != exits[0].ID {
			test.Fatalf("%d のはずが、履歴 %+v、終了 %+v でした", want, events[0], exits[0])
		}
		query.After = &model.HistoryCursor{Time: events[0].Time, ID: events[0].ID}
	}
	if rest, err := repo.ListEvents(test.Context(), query); err != nil || len(rest) != 0 {
		test.Errorf("最後の後は空のはずが %d 件、%v でした", len(rest), err)
	}
}

// TestHistoryRepository_CheckWorkload は、Workload がある場合と無い場合を見分けることを確かめる。
func TestHistoryRepository_CheckWorkload(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	repo := NewHistoryRepository(db)
	if err := repo.CheckWorkload(test.Context(), ownWorkload); !errors.Is(err, rule.ErrWorkloadNotFound) {
		test.Errorf("ErrWorkloadNotFound のはずが %v でした", err)
	}
	const tenant = "01997a3e-0000-7000-8000-0000000000aa"
	// Spec の行を作らずに確かめるため、外部キーを外す
	for _, statement := range []string{
		`INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib, quota_volume_gib, quota_workloads, created_at, updated_at)
			VALUES ('` + tenant + `', 'tenant', 't-aa', 1, 1, 1, 1, 1, now(), now())`,
		`SET session_replication_role = replica;
		INSERT INTO workloads (id, tenant_id, name, type, count, spec_version, restart_generation, generation, created_at, updated_at)
			VALUES ('` + ownWorkload.String() + `', '` + tenant + `', 'web', 'long_running', 1, 1, 0, 1, now(), now());
		SET session_replication_role = DEFAULT`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			test.Fatal(err)
		}
	}
	if err := repo.CheckWorkload(test.Context(), ownWorkload); err != nil {
		test.Errorf("あるはずが %v でした", err)
	}
}
