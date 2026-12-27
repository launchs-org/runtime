package model

import (
	"testing"
	"time"

	"github.com/launchs-org/shared/model"
)

// TestPipeline_Judge は、前の step の結果と制限時間による、step とパイプラインの判断を確かめる。
func TestPipeline_Judge(test *testing.T) {
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	earlier, later := now.Add(-time.Hour), now.Add(time.Second)
	text := func(value string) *string { return &value }
	succeeded := Job{Finished: true, FinishedAt: &earlier, Status: text(JobSucceeded)}
	failed := Job{Finished: true, FinishedAt: &earlier, Status: text(JobFailed), Reasons: orderReasons([]string{model.ReasonJobFailed})}
	skipped := Job{Finished: true, FinishedAt: &earlier, Status: text(model.WorkloadStatusSkipped)}
	ownTimeout := Job{Finished: true, FinishedAt: &earlier, Status: text(JobFailed), Reasons: orderReasons([]string{model.ReasonJobTimeout})}
	wholeTimeout := Job{Finished: true, FinishedAt: &later, Status: text(JobFailed), Reasons: orderReasons([]string{model.ReasonJobTimeout})}
	running := Job{StartedAt: &earlier, Status: text(JobRunning)}
	lost := failed
	lost.StartedAt = &earlier
	waiting := Job{}
	cases := []struct {
		name     string
		deadline time.Time
		steps    []Job
		closes   []string // 終わらせる step の状態
		result   string   // パイプラインの状態と理由。空なら終わらせない
	}{
		{"前が実行中", later, []Job{running, waiting}, nil, ""},
		{"前が成功", later, []Job{succeeded, waiting}, nil, ""},
		{"前が失敗", later, []Job{failed, waiting, waiting}, []string{"skipped", "skipped"}, ""},
		{"前が飛ばされた", later, []Job{failed, skipped, waiting}, []string{"skipped"}, ""},
		{"制限時間の 1 秒前", later, []Job{running, waiting}, nil, ""},
		// 始めた step は、Job の判定を待つ
		{"制限時間ちょうど", now, []Job{running, waiting}, []string{"skipped"}, ""},
		{"猶予の 1 秒前", now.Add(-startedStepGrace + time.Second), []Job{running}, nil, ""},
		{"猶予ちょうど", now.Add(-startedStepGrace), []Job{running, waiting}, []string{"failed", "skipped"}, ""},
		{"制限時間の 1 秒前に Kubernetes が止めた", earlier.Add(time.Second), []Job{ownTimeout, skipped}, nil, "failed timeout"},
		{"開始の記録の後に Job が無く、期限を過ぎた", earlier, []Job{lost, skipped}, nil, "failed timeout"},
		{"期限の前に失敗した始めた step", later, []Job{lost, skipped}, nil, "failed step_failed"},
		{"全部成功", now, []Job{succeeded, succeeded}, nil, "succeeded "},
		{"途中で失敗", later, []Job{succeeded, failed, skipped}, nil, "failed step_failed"},
		{"全体の時間切れで skipped", now, []Job{succeeded, skipped}, nil, "failed timeout"},
		{"全体の時間切れで止めた", now, []Job{wholeTimeout, skipped}, nil, "failed timeout"},
		{"step の時間切れ", later, []Job{ownTimeout, skipped}, nil, "failed step_failed"},
	}
	for _, testCase := range cases {
		decision := Pipeline{Deadline: testCase.deadline, Steps: testCase.steps}.Judge(now)
		var closes []string
		for _, closing := range decision.Closes {
			closes = append(closes, closing.State.Status)
		}
		result := ""
		if decision.Result != nil {
			reason := ""
			if decision.Result.Reason != nil {
				reason = *decision.Result.Reason
			}
			result = decision.Result.Status + " " + reason
		}
		if !equalStrings(closes, testCase.closes) || result != testCase.result {
			test.Errorf("%s: %v と %q のはずが %v と %q でした", testCase.name, testCase.closes, testCase.result, closes, result)
		}
	}
}

// equalStrings は、並びが同じかを返す。
func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
