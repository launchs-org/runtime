//go:build dbtest

package repository

import (
	"testing"
	"time"

	"github.com/launchs-org/watcher/base/fixture"

	"gorm.io/gorm"

	"github.com/launchs-org/watcher/history/model"
)

// countRows は、表の行の数を返す。
func countRows(test *testing.T, db *gorm.DB, table string) int64 {
	test.Helper()
	var count int64
	if err := db.Table(table).Count(&count).Error; err != nil {
		test.Fatal(err)
	}
	return count
}

// TestHistoryRepository_RecordExit は、同じ終了を1行にし、行の無い Workload の終了は何もしないことを確かめる。
func TestHistoryRepository_RecordExit(test *testing.T) {
	db := fixture.OpenWithWorkloads(test)
	repo := NewHistoryRepository(db)
	at := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	code := 137
	exit := model.InstanceExit{WorkloadID: fixture.WorkloadOne, Instance: "one-a", SpecVersion: 1, StartedAt: &at, FinishedAt: at, ExitCode: &code, Reason: model.ExitOOMKilled}
	later, missing := exit, exit
	later.FinishedAt, later.StartedAt, later.ExitCode = at.Add(time.Second), nil, nil
	missing.WorkloadID = "0190a1b2-0000-7000-8000-0000000000ff"
	for _, item := range []model.InstanceExit{exit, exit, later, missing} {
		if err := repo.RecordExit(test.Context(), item); err != nil {
			test.Fatal(err)
		}
	}
	if got := countRows(test, db, "instance_exits"); got != 2 {
		test.Errorf("2 行のはずが %d 行でした", got)
	}

	// 2 台が同じ終了を見たとき: 終了コードの分からないものは、時刻がずれていても1行にし、分かるものが来たら置き換える
	started := at.Add(time.Hour)
	unknown := model.InstanceExit{WorkloadID: fixture.WorkloadOne, Instance: "one-b", SpecVersion: 1, StartedAt: &started, FinishedAt: started.Add(time.Minute), Reason: model.ExitUnknown}
	shifted, known := unknown, unknown
	shifted.FinishedAt = unknown.FinishedAt.Add(time.Second)
	known.FinishedAt, known.ExitCode, known.Reason = unknown.FinishedAt.Add(-time.Second), &code, model.ExitStopped
	for _, item := range []model.InstanceExit{unknown, shifted, known, shifted} {
		if err := repo.RecordExit(test.Context(), item); err != nil {
			test.Fatal(err)
		}
		var rows int64
		if err := db.Table("instance_exits").Where("instance = 'one-b'").Count(&rows).Error; err != nil || rows != 1 {
			test.Errorf("いつも 1 行のはずが %d 行でした(%v)", rows, err)
		}
	}
	var reason string
	if err := db.Table("instance_exits").Where("instance = 'one-b'").Pluck("reason", &reason).Error; err != nil || reason != "stopped" {
		test.Errorf("終了コードの分かる stopped が残るはずが %q でした(%v)", reason, err)
	}
}

// TestHistoryRepository_Prune は、古いものと、Workload ごとの件数を超えたものだけを消すことを確かめる。
func TestHistoryRepository_Prune(test *testing.T) {
	db := fixture.OpenWithWorkloads(test)
	repo := NewHistoryRepository(db)
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	for _, statement := range []string{
		`INSERT INTO workload_events (workload_id, time, status, ready_count, spec_version, reasons) SELECT ?, ?::timestamptz - make_interval(hours => step), 'running', 1, 1, '[]' FROM generate_series(1, 30) step`,
		`INSERT INTO instance_exits (workload_id, finished_at, instance, spec_version, reason) SELECT ?, ?::timestamptz - make_interval(hours => step), 'pod', 1, 'failed' FROM generate_series(1, 30) step`,
	} {
		for _, id := range []string{fixture.WorkloadOne.String(), fixture.WorkloadTwo.String()} {
			if err := db.Exec(statement, id, now).Error; err != nil {
				test.Fatal(err)
			}
		}
	}
	// 24 時間より古い 6 件が消え、残る 24 件(ちょうど 24 時間前は残る)
	for _, step := range []struct {
		keep int
		want int64
	}{{100, 48}, {5, 10}} {
		if err := repo.Prune(test.Context(), now.Add(-24*time.Hour), step.keep); err != nil {
			test.Fatal(err)
		}
		if events, exits := countRows(test, db, "workload_events"), countRows(test, db, "instance_exits"); events != step.want || exits != step.want {
			test.Errorf("%d 件まで残すと %d 行のはずが、履歴 %d、終了 %d でした", step.keep, step.want, events, exits)
		}
	}
	var oldest time.Time
	if err := db.Raw("SELECT min(time) FROM workload_events").Scan(&oldest).Error; err != nil || !oldest.Equal(now.Add(-5*time.Hour)) {
		test.Errorf("新しい方が残るはずが、一番古いのは %v、%v でした", oldest, err)
	}
}
