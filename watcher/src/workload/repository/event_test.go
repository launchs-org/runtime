//go:build dbtest

package repository

import (
	"testing"
	"time"

	"github.com/launchs-org/watcher/base/fixture"

	"gorm.io/gorm"

	"github.com/launchs-org/watcher/workload/model"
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
	db := fixture.OpenWithWorkloads(test)
	repo := NewWorkloadRepository(db)
	now := time.Date(2026, 12, 23, 1, 2, 3, 0, time.UTC)
	count := 2
	state := model.WorkloadState{Status: model.WorkloadRunning, ReadyCount: 2, ObservedGeneration: 7}
	event := &model.WorkloadEvent{At: now, Status: state.Status, ReadyCount: 2, Count: &count, SpecVersion: 1, RestartGeneration: new(int),
		Reasons: []model.Reason{{Code: "crash_loop", Message: "落ちました"}}}
	// 2回目は、前の状態が無い(NULL)という判断が古いので、書かない
	for range 2 {
		if err := repo.UpdateState(test.Context(), fixture.WorkloadOne, state, event); err != nil {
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
		if err := repo.UpdateState(test.Context(), fixture.WorkloadOne, state, event); err != nil {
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
	if err := repo.UpdateState(test.Context(), fixture.WorkloadOne, state, event); err == nil {
		test.Fatal("履歴を書けなければ失敗するはずです")
	}
	workloads, err := repo.List(test.Context())
	if err != nil || *workloads[0].Status != model.WorkloadRunning {
		test.Errorf("状態は前のままのはずが %v、%v でした", *workloads[0].Status, err)
	}
}
