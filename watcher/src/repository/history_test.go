//go:build dbtest

package repository

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/watcher/model"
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

// TestWorkloadRepository_UpdateStateEvent は、状態と履歴を一緒に書き、前の状態が今の行と違えば、どちらも書かないことを確かめる。
func TestWorkloadRepository_UpdateStateEvent(test *testing.T) {
	db := openWithWorkloads(test)
	repo := NewWorkloadRepository(db)
	now := time.Date(2026, 12, 23, 1, 2, 3, 0, time.UTC)
	count := 2
	state := model.WorkloadState{Status: model.WorkloadRunning, ReadyCount: 2, ObservedGeneration: 7}
	event := &model.WorkloadEvent{At: now, Status: state.Status, ReadyCount: 2, Count: &count, SpecVersion: 1, RestartGeneration: new(int),
		Reasons: []model.Reason{{Code: "crash_loop", Message: "落ちました"}}}
	// 2回目は、前の状態が無い(NULL)という判断が古いので、書かない
	for range 2 {
		if err := repo.UpdateState(test.Context(), workloadOne, state, event); err != nil {
			test.Fatal(err)
		}
	}
	var row struct {
		PreviousStatus *string
		Status         string
		Count          int
		Time           time.Time
		Reason         string
	}
	if err := db.Raw(`SELECT previous_status, status, count, time, reasons->0->>'code' AS reason FROM workload_events`).Scan(&row).Error; err != nil {
		test.Fatal(err)
	}
	if countRows(test, db, "workload_events") != 1 || row.PreviousStatus != nil || row.Status != "running" || row.Count != 2 || !row.Time.Equal(now) || row.Reason != "crash_loop" {
		test.Errorf("履歴が 1 件のはずが %+v でした", row)
	}

	// 前の状態が同じでも、直前の1件と同じ中身なら足さない(重なったリーダーが、同じ変化を2回残さない)。理由だけでも違えば足す
	status, ready := model.WorkloadRunning, 2
	event.PreviousStatus, event.PreviousReadyCount = &status, &ready
	for _, step := range []struct {
		reasons []model.Reason
		want    int64
	}{{event.Reasons, 1}, {nil, 2}, {nil, 2}} {
		event.Reasons = step.reasons
		if err := repo.UpdateState(test.Context(), workloadOne, state, event); err != nil {
			test.Fatal(err)
		}
		if got := countRows(test, db, "workload_events"); got != step.want {
			test.Errorf("%d 件のはずが %d 件でした", step.want, got)
		}
	}

	// 履歴を書けなければ、状態も書かない(版が NULL になる event は作れないので、表を消して失敗させる)
	if err := db.Exec("DROP TABLE workload_events").Error; err != nil {
		test.Fatal(err)
	}
	state.Status = model.WorkloadDegraded
	if err := repo.UpdateState(test.Context(), workloadOne, state, event); err == nil {
		test.Fatal("履歴を書けなければ失敗するはずです")
	}
	workloads, err := repo.List(test.Context())
	if err != nil || *workloads[0].Status != model.WorkloadRunning {
		test.Errorf("状態は前のままのはずが %v、%v でした", *workloads[0].Status, err)
	}
}

// TestHistoryRepository_RecordExit は、同じ終了を1行にし、行の無い Workload の終了は何もしないことを確かめる。
func TestHistoryRepository_RecordExit(test *testing.T) {
	db := openWithWorkloads(test)
	repo := NewHistoryRepository(db)
	at := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	code := 137
	exit := model.InstanceExit{WorkloadID: workloadOne, Instance: "one-a", SpecVersion: 1, StartedAt: &at, FinishedAt: at, ExitCode: &code, Reason: model.ExitOOMKilled}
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
	unknown := model.InstanceExit{WorkloadID: workloadOne, Instance: "one-b", SpecVersion: 1, StartedAt: &started, FinishedAt: started.Add(time.Minute), Reason: model.ExitUnknown}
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
	db := openWithWorkloads(test)
	repo := NewHistoryRepository(db)
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	for _, statement := range []string{
		`INSERT INTO workload_events (workload_id, time, status, ready_count, spec_version, reasons) SELECT ?, ?::timestamptz - make_interval(hours => step), 'running', 1, 1, '[]' FROM generate_series(1, 30) step`,
		`INSERT INTO instance_exits (workload_id, finished_at, instance, spec_version, reason) SELECT ?, ?::timestamptz - make_interval(hours => step), 'pod', 1, 'failed' FROM generate_series(1, 30) step`,
	} {
		for _, id := range []string{workloadOne.String(), workloadTwo.String()} {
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
