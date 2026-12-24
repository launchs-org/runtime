package model

import (
	"testing"

	"github.com/launchs-org/watcher/base/rule"
)

// TestClaimObservation_Judge は、ready、resizing、理由、失われた場合を確かめる。
func TestClaimObservation_Judge(test *testing.T) {
	volume := Volume{SizeGiB: 3}
	cases := []struct {
		name        string
		observation ClaimObservation
		status      string // 空なら書かない
		observed    int
		reason      string
	}{
		{name: "PVC が無ければ書かない"},
		{name: "Pending でも使える。容量を変えた後も ready", observation: ClaimObservation{Found: true, RequestedGiB: 2}, status: VolumeReady, observed: 3},
		{name: "Bound は実際の容量", observation: ClaimObservation{Found: true, Bound: true, RequestedGiB: 3, CapacityGiB: 3}, status: VolumeReady, observed: 3},
		{name: "容量が足りなければ resizing", observation: ClaimObservation{Found: true, Bound: true, RequestedGiB: 3, CapacityGiB: 2}, status: VolumeResizing, observed: 2},
		{name: "断られた理由を出す", observation: ClaimObservation{Found: true, Bound: true, RequestedGiB: 3, CapacityGiB: 2, ResizeError: "増やせません"},
			status: VolumeResizing, observed: 2, reason: "増やせません"},
		{name: "消している途中", observation: ClaimObservation{Found: true, Terminating: true, RequestedGiB: 3}, status: VolumeCreating, observed: 3, reason: claimTerminating},
		{name: "別の PVC", observation: ClaimObservation{Foreign: true}, status: VolumeCreating, observed: 3, reason: claimForeign},
		{name: "足りていれば理由は出さない", observation: ClaimObservation{Found: true, RequestedGiB: 3, ResizeError: "古い"}, status: VolumeReady, observed: 3},
		{name: "失われた", observation: ClaimObservation{Found: true, Lost: true, RequestedGiB: 3}, status: VolumeCreating, observed: 3, reason: claimLost},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			state, known := testCase.observation.Judge(volume)
			if known != (testCase.status != "") {
				test.Fatalf("書くかどうかが違います: %v、%+v", known, state)
			}
			reason := ""
			if state.Reason != nil {
				reason = *state.Reason
			}
			if state.Status != testCase.status || state.ObservedSizeGiB != testCase.observed || reason != testCase.reason {
				test.Errorf("%s、%d、%q のはずが %s、%d、%q でした", testCase.status, testCase.observed, testCase.reason, state.Status, state.ObservedSizeGiB, reason)
			}
		})
	}
}

// TestClaimObservation_JudgeGone は、使えていた PVC が無くなったら creating に戻すことを確かめる。
func TestClaimObservation_JudgeGone(test *testing.T) {
	ready := VolumeReady
	state, known := ClaimObservation{}.Judge(Volume{SizeGiB: 3, Status: &ready})
	if !known || state.Status != VolumeCreating {
		test.Errorf("creating のはずが %v、%+v でした", known, state)
	}
}

// TestVolume_Matches は、同じ判断は書かないことと、行うことの決め方を確かめる。
func TestVolume_Matches(test *testing.T) {
	ready, observed := VolumeReady, 3
	volume := Volume{SizeGiB: 3, Status: &ready, ObservedSizeGiB: &observed}
	state, _ := ClaimObservation{Found: true, RequestedGiB: 3}.Judge(volume)
	if !volume.Matches(state) {
		test.Errorf("同じ判断のはずが違います: %+v", state)
	}
	text := "x"
	state.Reason = &text
	if volume.Matches(state) {
		test.Error("理由が違えば書くはずです")
	}
	cases := map[rule.Action]Volume{
		rule.ActionObserve: {}, rule.ActionSkip: {TenantDeleting: true, DeleteRequested: true}, rule.ActionFinishDelete: {DeleteRequested: true},
	}
	for want, target := range cases {
		if got := target.Action(); got != want {
			test.Errorf("%v のはずが %v でした", want, got)
		}
	}
}
