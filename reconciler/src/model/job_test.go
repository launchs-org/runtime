package model

import (
	"testing"
	"time"
)

// TestJobRecord_Action は、job に行うことの決め方と、片付けまでの 30 秒の端を確かめる。
func TestJobRecord_Action(test *testing.T) {
	now := time.Unix(1000, 0)
	ago := func(seconds int) *time.Time {
		at := now.Add(-time.Duration(seconds) * time.Second)
		return &at
	}
	ready := WorkloadRecord{TenantReady: true}
	cases := []struct {
		name   string
		record JobRecord
		want   JobAction
	}{
		{"実行する", JobRecord{WorkloadRecord: ready}, JobRun},
		{"始めた後も同じ", JobRecord{WorkloadRecord: ready, StartedAt: ago(5)}, JobRun},
		{"Tenant が用意できるまで待つ", JobRecord{}, JobSkip},
		{"Tenant の削除中は何もしない", JobRecord{WorkloadRecord: WorkloadRecord{TenantDeleting: true, DeleteRequested: true}}, JobSkip},
		{"削除中は消す", JobRecord{WorkloadRecord: WorkloadRecord{DeleteRequested: true}}, JobDelete},
		{"終わって 29 秒は残す", JobRecord{WorkloadRecord: ready, FinishedAt: ago(29)}, JobSkip},
		{"終わって 30 秒で消す", JobRecord{WorkloadRecord: ready, FinishedAt: ago(30)}, JobDelete},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := testCase.record.Action(now); got != testCase.want {
				test.Errorf("%v のはずが %v でした", testCase.want, got)
			}
		})
	}
}
