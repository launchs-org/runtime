package model

import "time"

// WorkloadState は、Kubernetes を見て判断した Workload の状態。DB の状態の列に、まとめて書く。
type WorkloadState struct {
	Status              string
	ReadyCount          int
	ObservedSpecVersion *int       // 全台への反映が終わった版。終わっていなければ、今 DB にある値のまま
	ObservedGeneration  int64      // 判断に使った行を読んだときの generation
	SettledGeneration   *int64     // 反映が終わったときの generation。終わっていなければ、今 DB にある値のまま
	UnreadySince        *time.Time // 今のあるべき状態になっていない時間の始まり。なっていれば nil
	Reasons             []Reason   // 理由。足りていない間だけ。大事な順

	// NeedsFailedInstances は、追い出された Instance(Failed)も読んで、もう一度判断するべきかを表す。DB には書かない。
	// 普段の一覧から終わった Instance を除いているので、足りていない間だけ、別に読む。
	NeedsFailedInstances bool
}

// Matches は、DB にある状態が、判断した状態と同じかを返す。同じなら書かない(同じ値を書き続けて、DB に無駄な負荷をかけないため)。
// 時刻は、一度入れたら動かさない値(unready_since)だけなので、毎回違う値になって書き続けることは無い。
func (workload Workload) Matches(state WorkloadState) bool {
	if workload.Status == nil || *workload.Status != state.Status {
		return false
	}
	if workload.ReadyCount == nil || *workload.ReadyCount != state.ReadyCount {
		return false
	}
	if workload.ObservedGeneration == nil || *workload.ObservedGeneration != state.ObservedGeneration {
		return false
	}
	return sameInt(workload.ObservedSpecVersion, state.ObservedSpecVersion) &&
		sameInt64(workload.SettledGeneration, state.SettledGeneration) &&
		sameTime(workload.UnreadySince, state.UnreadySince) && sameReasons(workload.Reasons, state.Reasons)
}

// sameInt は、2つの int のポインターが、どちらも nil か、同じ値かを返す。
func sameInt(left, right *int) bool {
	return (left == nil) == (right == nil) && (left == nil || *left == *right)
}

// sameInt64 は、2つの int64 のポインターが、どちらも nil か、同じ値かを返す。
func sameInt64(left, right *int64) bool {
	return (left == nil) == (right == nil) && (left == nil || *left == *right)
}

// sameTime は、2つの時刻のポインターが、どちらも nil か、同じ時刻かを返す。
func sameTime(left, right *time.Time) bool {
	return (left == nil) == (right == nil) && (left == nil || left.Equal(*right))
}

// sameReasons は、2つの理由の並びが、順番まで同じかを返す。
func sameReasons(left, right []Reason) bool {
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
