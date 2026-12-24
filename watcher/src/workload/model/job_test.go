package model

import (
	"testing"
	"time"

	"github.com/launchs-org/watcher/base/rule"

	"github.com/launchs-org/shared/model"
)

// TestJobObservation_Judge は、成功、失敗、時間切れ、待っても直らない理由、Job が消えた場合、60 秒の端を確かめる。
func TestJobObservation_Judge(test *testing.T) {
	now := time.Unix(10000, 0)
	ago := func(seconds int) time.Time { return now.Add(-time.Duration(seconds) * time.Second) }
	started := func(seconds int) Job {
		at := ago(seconds)
		return Job{Generation: 1, StartedAt: &at}
	}
	exit := func(code, secondsAgo int, problems ...string) InstanceObservation {
		instance := InstanceObservation{ExitCode: &code, ExitedAt: ago(secondsAgo)}
		for _, problem := range problems {
			instance.Problems = append(instance.Problems, InstanceProblem{Code: problem, At: instance.ExitedAt})
		}
		return instance
	}
	waiting := func(code string, placedSeconds int) InstanceObservation {
		return InstanceObservation{PlacedAt: ago(placedSeconds), Problems: []InstanceProblem{{Code: code}}}
	}
	cases := []struct {
		name        string
		job         Job
		observation JobObservation
		unknown     bool
		status      string
		exitCode    int // -1 は nil
		reasons     []string
	}{
		{name: "始める前に Job が無ければ、書かない", job: Job{}, unknown: true},
		{name: "始めた後に Job が無ければ失敗", job: started(5), status: JobFailed, exitCode: -1, reasons: []string{model.ReasonJobFailed}},
		{name: "成功", job: started(5), observation: JobObservation{Found: true, Complete: true, Instances: []InstanceObservation{exit(1, 9, model.ReasonCrashLoop), exit(0, 1)}},
			status: JobSucceeded, exitCode: 0},
		{name: "尽きて失敗。最後の終了コード", job: started(5), observation: JobObservation{Found: true, Failed: true, Instances: []InstanceObservation{exit(3, 9), exit(7, 1, model.ReasonCrashLoop)}},
			status: JobFailed, exitCode: 7, reasons: []string{model.ReasonJobFailed}},
		{name: "時間切れ", job: started(5), observation: JobObservation{Found: true, Failed: true, DeadlineExceeded: true},
			status: JobFailed, exitCode: -1, reasons: []string{model.ReasonJobTimeout}},
		{name: "時間切れは、実行中の理由を残し、前の回の終了コードを返さない",
			job:         Job{Reasons: []Reason{{Code: model.ReasonImagePullFailed}}},
			observation: JobObservation{Found: true, Failed: true, DeadlineExceeded: true, Instances: []InstanceObservation{exit(1, 9)}},
			status:      JobFailed, exitCode: -1, reasons: []string{model.ReasonImagePullFailed, model.ReasonJobTimeout}},
		{name: "メモリ不足は条件を待つ", job: started(5), observation: JobObservation{Found: true, Instances: []InstanceObservation{exit(137, 1, model.ReasonOOMKilled)}},
			status: JobRunning, exitCode: -1, reasons: []string{model.ReasonOOMKilled}},
		{name: "イメージの名前の誤りは、すぐ失敗", job: started(5), observation: JobObservation{Found: true, Instances: []InstanceObservation{waiting(model.ReasonInvalidImageName, 1)}},
			status: JobFailed, exitCode: -1, reasons: []string{model.ReasonInvalidImageName}},
		{name: "設定の失敗は 10 秒待つ", job: started(5), observation: JobObservation{Found: true, Instances: []InstanceObservation{waiting(model.ReasonCreateContainerConfigError, 9)}},
			status: JobRunning, exitCode: -1},
		{name: "設定の失敗が 10 秒続けば失敗", job: started(30), observation: JobObservation{Found: true, Instances: []InstanceObservation{waiting(model.ReasonCreateContainerConfigError, 10)}},
			status: JobFailed, exitCode: -1, reasons: []string{model.ReasonCreateContainerConfigError}},
		{name: "Instance が無くても 59 秒は理由なし", job: started(59), observation: JobObservation{Found: true}, status: JobRunning, exitCode: -1},
		{name: "60 秒で create_failed", job: started(60), observation: JobObservation{Found: true}, status: JobRunning, exitCode: -1, reasons: []string{model.ReasonCreateFailed}},
		{name: "始める前の止めた Job は running", job: Job{}, observation: JobObservation{Found: true, Suspended: true}, status: JobRunning, exitCode: -1},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			state, known := testCase.observation.Judge(testCase.job, now)
			if known == testCase.unknown {
				test.Fatalf("書くかどうかが違います: %v、%+v", known, state)
			}
			if testCase.unknown {
				return
			}
			got := -1
			if state.ExitCode != nil {
				got = *state.ExitCode
			}
			if state.Status != testCase.status || got != testCase.exitCode || !sameCodes(codesOf(state.Reasons), testCase.reasons) {
				test.Errorf("%s、%d、%v のはずが %s、%d、%v でした", testCase.status, testCase.exitCode, testCase.reasons, state.Status, got, codesOf(state.Reasons))
			}
			if (state.FinishedAt != nil) != (testCase.status != JobRunning) {
				test.Errorf("終わった時刻は、終わったときだけ: %v", state.FinishedAt)
			}
		})
	}
}

// TestJob_Matches は、同じ判断は書かず、終わった判断は必ず書くこと、記録済みを見ないことを確かめる。
func TestJob_Matches(test *testing.T) {
	status, generation, ready := JobRunning, int64(1), 1
	job := Job{Generation: 1, Status: &status, ObservedGeneration: &generation, ReadyCount: &ready}
	state, _ := JobObservation{Found: true, Instances: []InstanceObservation{{Ready: true}}}.Judge(job, time.Unix(0, 0))
	if !job.Matches(state) {
		test.Errorf("同じ判断のはずが違います: %+v", state)
	}
	finished := time.Unix(0, 0)
	state.FinishedAt = &finished
	if job.Matches(state) {
		test.Error("終わった判断は書くはずです")
	}
	cases := map[rule.Action]Job{
		rule.ActionObserve: {}, rule.ActionSkip: {Finished: true}, rule.ActionFinishDelete: {Finished: true, DeleteRequested: true},
	}
	for want, target := range cases {
		if got := target.Action(); got != want {
			test.Errorf("%+v は %v のはずが %v でした", target, want, got)
		}
	}
}
