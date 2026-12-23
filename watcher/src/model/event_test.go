package model

import (
	"testing"
	"time"
)

// TestWorkload_EventOf は、利用者から見て変わったときだけ、前と後の状態を持つ履歴ができることを確かめる。
func TestWorkload_EventOf(test *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	status, ready, observed := WorkloadRunning, 2, int64(3)
	workload := Workload{Count: 2, SpecVersion: 4, RestartGeneration: 1, Generation: 3, Status: &status, ReadyCount: &ready, ObservedGeneration: &observed}
	same := WorkloadState{Status: WorkloadRunning, ReadyCount: 2, ObservedGeneration: 3}
	cases := []struct {
		name   string
		change func(state *WorkloadState)
		want   bool
	}{
		{"何も変わらない", func(*WorkloadState) {}, false},
		{"測り始めの時刻だけが変わる", func(state *WorkloadState) { state.UnreadySince = &now }, false},
		{"使える数が減る", func(state *WorkloadState) { state.ReadyCount = 1 }, true},
		{"状態が変わる", func(state *WorkloadState) { state.Status = WorkloadDegraded }, true},
		{"理由が変わる", func(state *WorkloadState) { state.Reasons = []Reason{{Code: "crash_loop"}} }, true},
		{"あるべき状態が変わった後を見た", func(state *WorkloadState) { state.ObservedGeneration = 4 }, true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			state := same
			testCase.change(&state)
			event := workload.EventOf(state, now)
			if (event != nil) != testCase.want {
				test.Fatalf("履歴を残すかは %v のはずが %+v でした", testCase.want, event)
			}
			if event != nil && (*event.PreviousStatus != WorkloadRunning || *event.PreviousReadyCount != 2 || event.Status != state.Status ||
				event.ReadyCount != state.ReadyCount || *event.Count != 2 || event.SpecVersion != 4 || *event.RestartGeneration != 1 || !event.At.Equal(now)) {
				test.Errorf("前と後の状態と、あるべき状態を持つはずが %+v でした", event)
			}
		})
	}
	if first := (Workload{}).EventOf(same, now); first == nil || first.PreviousStatus != nil {
		test.Errorf("初めて見たときは、前の状態が無い履歴のはずが %+v でした", first)
	}
}

// TestJob_EventOf は、job の履歴が、台数を持たず、変わったときだけできることを確かめる。
func TestJob_EventOf(test *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	status, ready := JobRunning, 1
	job := Job{Status: &status, ReadyCount: &ready}
	if event := job.EventOf(JobState{Status: JobRunning, ReadyCount: 1}, now); event != nil {
		test.Errorf("変わらなければ残さないはずが %+v でした", event)
	}
	event := job.EventOf(JobState{Status: JobSucceeded}, now)
	if event == nil || event.Status != JobSucceeded || *event.PreviousStatus != JobRunning || event.Count != nil || event.SpecVersion != 1 {
		test.Errorf("終わったことが残るはずが %+v でした", event)
	}
}
