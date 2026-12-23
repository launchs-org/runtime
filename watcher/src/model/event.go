package model

import "time"

// WorkloadEvent は、状態の履歴の1件(workload_events の1行)。
// 変わった後の状態に、そのときのあるべき状態(台数、版、再起動の回数)を添える。前の1件と比べれば、デプロイや台数の変更も分かる。
type WorkloadEvent struct {
	At                 time.Time
	PreviousStatus     *string // 変わる前の状態。初めて見たときは nil
	PreviousReadyCount *int
	Status             string
	ReadyCount         int
	Count              *int // job は nil
	SpecVersion        int
	RestartGeneration  *int // job は nil
	Reasons            []Reason
}

// EventOf は、判断した状態を書くときに、履歴に残す1件を返す。利用者から見て変わらなければ nil。
// 測り始めの時刻(unready_since)などの、判断のためだけの列が変わったときは残さない。
func (workload Workload) EventOf(state WorkloadState, now time.Time) *WorkloadEvent {
	same := workload.ObservedGeneration != nil && *workload.ObservedGeneration == state.ObservedGeneration
	if same && sameVisible(workload.Status, workload.ReadyCount, state.Status, state.ReadyCount) && sameReasons(workload.Reasons, state.Reasons) {
		return nil
	}
	count, restarts := workload.Count, workload.RestartGeneration
	return &WorkloadEvent{
		At: now, PreviousStatus: workload.Status, PreviousReadyCount: workload.ReadyCount, Status: state.Status, ReadyCount: state.ReadyCount,
		Count: &count, SpecVersion: workload.SpecVersion, RestartGeneration: &restarts, Reasons: state.Reasons,
	}
}

// EventOf は、job の状態を書くときに、履歴に残す1件を返す。利用者から見て変わらなければ nil。
func (job Job) EventOf(state JobState, now time.Time) *WorkloadEvent {
	if sameVisible(job.Status, job.ReadyCount, state.Status, state.ReadyCount) && sameReasons(job.Reasons, state.Reasons) {
		return nil
	}
	return &WorkloadEvent{
		At: now, PreviousStatus: job.Status, PreviousReadyCount: job.ReadyCount, Status: state.Status, ReadyCount: state.ReadyCount,
		SpecVersion: jobSpecVersion, Reasons: state.Reasons,
	}
}

// jobSpecVersion は、job の Spec の版。job は作成時の v1 だけを持つ(dev-docs/concepts.md の「job」)。
const jobSpecVersion = 1

// sameVisible は、状態と、使える数が、前と同じかを返す。
func sameVisible(status *string, readyCount *int, newStatus string, newReadyCount int) bool {
	return status != nil && *status == newStatus && readyCount != nil && *readyCount == newReadyCount
}
