package model

import (
	"testing"
	"time"
)

// TestJob_PipelineTurn は、パイプラインの step を始める判断(順番、制限時間の 1 秒前とちょうど)と、残り時間を確かめる。
func TestJob_PipelineTurn(test *testing.T) {
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	started := now.Add(-time.Minute)
	ready := JobRecord{WorkloadRecord: WorkloadRecord{TenantReady: true}}
	cases := []struct {
		name    string
		step    JobTurn
		started *time.Time
		want    JobAction
	}{
		{"順番が来た", JobTurn{Deadline: now.Add(time.Hour)}, nil, JobRun},
		{"前の step が終わっていない", JobTurn{Waiting: true, Deadline: now.Add(time.Hour)}, nil, JobSkip},
		{"制限時間の 1 秒前", JobTurn{Deadline: now.Add(time.Second)}, nil, JobRun},
		{"制限時間ちょうど", JobTurn{Deadline: now}, nil, JobSkip},
		// 始めた後は、続きを行う(Job が無ければ、cluster は作り直さない)
		{"始めた後の制限時間", JobTurn{Deadline: now}, &started, JobRun},
	}
	for _, testCase := range cases {
		record := ready
		record.Step, record.StartedAt = &testCase.step, testCase.started
		if got := record.Action(now); got != testCase.want {
			test.Errorf("%s: %v のはずが %v でした", testCase.name, testCase.want, got)
		}
	}
	for _, testCase := range []struct {
		left time.Duration
		want int
	}{{90 * time.Second, 90}, {1500 * time.Millisecond, 2}, {time.Millisecond, 1}, {-time.Second, 1}} {
		record := ready
		record.Step = &JobTurn{Deadline: now.Add(testCase.left)}
		if got := record.RunSeconds(now); got != testCase.want {
			test.Errorf("残り %v は %d 秒のはずが %d でした", testCase.left, testCase.want, got)
		}
	}
	if ready.RunSeconds(now) != 0 {
		test.Error("step でなければ上限なしのはずです")
	}
}
