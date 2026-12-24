package model

import (
	"slices"
	"testing"
	"time"

	sharedmodel "github.com/launchs-org/shared/model"
)

// readyPod は、今の版で、準備ができて 10 秒を過ぎた Instance。
func readyPod(now time.Time) InstanceObservation {
	return InstanceObservation{SpecVersion: 2, Ready: true, ReadySince: now.Add(-time.Minute), PlacedAt: now.Add(-time.Hour), StartedAt: now.Add(-time.Hour)}
}

// newPod は、今の版で、準備ができていない Instance。問題を渡せる。
func newPod(now time.Time, problems ...InstanceProblem) InstanceObservation {
	return InstanceObservation{SpecVersion: 2, PlacedAt: now.Add(-time.Minute), StartedAt: now.Add(-50 * time.Second), Problems: problems}
}

// oldPod は、古い版(1)の Instance。準備ができていない。
func oldPod(now time.Time, problems ...InstanceProblem) InstanceObservation {
	return InstanceObservation{SpecVersion: 1, PlacedAt: now.Add(-time.Hour), Problems: problems}
}

// rolloutWorkload は、版 2 への反映の途中(generation 5、settled は 4)で、Tenant が ready の、2 台の Workload。
func rolloutWorkload(since *time.Time) Workload {
	observed, settled := int64(5), int64(4)
	return Workload{
		Count: 2, SpecVersion: 2, Generation: 5, TenantReady: true, DeployTimeoutSecs: 300, ObservedGeneration: &observed,
		SettledGeneration: &settled, UnreadySince: since, ObservedSpecVersion: intPointer(1),
	}
}

// rollingObservation は、新しい Instance が 1 台まだ準備できていない、更新の途中の様子。
func rollingObservation(now time.Time, problems ...InstanceProblem) WorkloadObservation {
	return WorkloadObservation{
		Found: true, Generation: 5, ObservedGeneration: 5, DesiredInstances: 2, TemplateSpecVersion: 2,
		TotalInstances: 3, UpdatedInstances: 1, AvailableInstances: 2, InstanceCount: 3, ReadyInstanceCount: 2,
		Instances: []InstanceObservation{oldPod(now), oldPod(now), newPod(now, problems...)},
	}
}

// codesOf は、理由の code の並びを返す。
func codesOf(reasons []Reason) []string {
	codes := []string{}
	for _, reason := range reasons {
		codes = append(codes, reason.Code)
	}
	return codes
}

// sameCodes は、2つの code の並びが同じかを返す。
func sameCodes(left, right []string) bool {
	return slices.Equal(left, right)
}

// TestWorkloadObservation_JudgeRollout は、反映の途中の判断(時間切れ、待っても直らない理由、時間を測り始める時刻)を確かめる。
func TestWorkloadObservation_JudgeRollout(test *testing.T) {
	now := testNow()
	since := now.Add(-100 * time.Second)
	crash := InstanceProblem{Code: sharedmodel.ReasonCrashLoop, At: now.Add(-10 * time.Second)}
	cases := []struct {
		name       string
		workload   Workload
		observe    WorkloadObservation
		wantStatus string
		wantCodes  []string
		wantSince  *time.Time
	}{
		{"途中で、問題が無ければ progressing で、時間を測る", rolloutWorkload(&since), rollingObservation(now), WorkloadProgressing, []string{}, &since},
		{"時間切れの 1 秒前は progressing", rolloutWorkload(timePointer(now.Add(-300*time.Second + time.Second))), rollingObservation(now), WorkloadProgressing, []string{}, nil},
		{"ちょうど deploy_timeout_seconds で degraded と deploy_timeout", rolloutWorkload(timePointer(now.Add(-300 * time.Second))), rollingObservation(now), WorkloadDegraded,
			[]string{sharedmodel.ReasonDeployTimeout}, nil},
		{"すぐ落ちる理由は reasons に入るが、それだけでは degraded にしない", rolloutWorkload(&since), rollingObservation(now, crash), WorkloadProgressing,
			[]string{sharedmodel.ReasonCrashLoop}, &since},
		{"新しい Pod の InvalidImageName は時間切れの前でも degraded", rolloutWorkload(&since), rollingObservation(now, InstanceProblem{Code: sharedmodel.ReasonInvalidImageName}), WorkloadDegraded,
			[]string{sharedmodel.ReasonInvalidImageName}, &since},
		{"新しい Pod の OOMKilled(測り始めより後)は degraded", rolloutWorkload(&since), rollingObservation(now, InstanceProblem{Code: sharedmodel.ReasonOOMKilled, At: now.Add(-5 * time.Second)}), WorkloadDegraded,
			[]string{sharedmodel.ReasonOOMKilled}, &since},
		{"測り始めの 60 秒前より古い OOMKilled は、過去のことなので失敗にしない", rolloutWorkload(&since), rollingObservation(now, InstanceProblem{Code: sharedmodel.ReasonOOMKilled, At: since.Add(-61 * time.Second)}), WorkloadProgressing,
			[]string{}, &since},
		{"測り始めの 60 秒前以内の OOMKilled は失敗にする(気づくまでの遅れの余裕)", rolloutWorkload(&since), rollingObservation(now, InstanceProblem{Code: sharedmodel.ReasonOOMKilled, At: since.Add(-59 * time.Second)}), WorkloadDegraded,
			[]string{sharedmodel.ReasonOOMKilled}, &since},
		{"ImagePullBackOff は reasons に入るだけで degraded にしない", rolloutWorkload(&since), rollingObservation(now, InstanceProblem{Code: sharedmodel.ReasonImagePullFailed}), WorkloadProgressing,
			[]string{sharedmodel.ReasonImagePullFailed}, &since},
		{"CreateContainerConfigError は、Pod がノードに置かれて 10 秒未満なら入れない", rolloutWorkload(&since), withNewPodAge(rollingObservation(now, InstanceProblem{Code: sharedmodel.ReasonCreateContainerConfigError}), now, 9*time.Second), WorkloadProgressing,
			[]string{}, &since},
		{"CreateContainerConfigError は、Pod がノードに置かれて 10 秒以上なら degraded", rolloutWorkload(&since), withNewPodAge(rollingObservation(now, InstanceProblem{Code: sharedmodel.ReasonCreateContainerConfigError}), now, 10*time.Second), WorkloadDegraded,
			[]string{sharedmodel.ReasonCreateContainerConfigError}, &since},
		{"古い版の Pod の理由は入れない(更新中に、古い版の OOMKilled などで失敗にしない)",
			rolloutWorkload(&since), withOldProblem(rollingObservation(now), now, InstanceProblem{Code: sharedmodel.ReasonOOMKilled, At: now.Add(-time.Second)}), WorkloadProgressing, []string{}, &since},
		{"Tenant が ready になるまでは、時間を測り始めない", withTenantReady(rolloutWorkload(nil), false), rollingObservation(now), WorkloadProgressing, []string{}, nil},
		{"測り始めが NULL の途中の行(列を足す前から)は、今の時刻を入れる", rolloutWorkload(nil), rollingObservation(now), WorkloadProgressing, []string{}, &now},
		{"generation が変わったのを初めて見たら、測り始めを今に入れ直す", withObserved(rolloutWorkload(&since), 4), rollingObservation(now), WorkloadProgressing, []string{}, &now},
		{"deploy_timeout_seconds が下限(30)より短い前の版は 30 秒とみなす(30 秒ちょうどで失敗)", withTimeout(rolloutWorkload(timePointer(now.Add(-30*time.Second))), 5), rollingObservation(now), WorkloadDegraded,
			[]string{sharedmodel.ReasonDeployTimeout}, nil},
		{"下限より短い前の版は、30 秒の 1 秒前では失敗にしない", withTimeout(rolloutWorkload(timePointer(now.Add(-29*time.Second))), 5), rollingObservation(now), WorkloadProgressing,
			[]string{}, timePointer(now.Add(-29 * time.Second))},
		{"上限超過(Deployment の条件)は、reasons に入る", rolloutWorkload(&since), withDeploymentProblem(rollingObservation(now), sharedmodel.ReasonQuotaExceeded), WorkloadProgressing,
			[]string{sharedmodel.ReasonQuotaExceeded}, &since},
		{"degraded の間に、この回は理由が見つからなくても、前の理由を引き継ぎ、degraded のまま", withDegraded(rolloutWorkload(&since), sharedmodel.ReasonCrashLoop), rollingObservation(now), WorkloadDegraded,
			[]string{sharedmodel.ReasonCrashLoop}, &since},
		{"degraded の間に、待っても直らない理由が一瞬見つからなくても、引き継いで degraded のまま(行き来しない)", withDegraded(rolloutWorkload(&since), sharedmodel.ReasonOOMKilled),
			rollingObservation(now), WorkloadDegraded, []string{sharedmodel.ReasonOOMKilled}, &since},
		{"degraded の行でも、新しい generation の最初の判断では引き継がない", withObserved(withDegraded(rolloutWorkload(&since), sharedmodel.ReasonOOMKilled), 4),
			rollingObservation(now), WorkloadProgressing, []string{}, &now},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			state := testCase.observe.Judge(testCase.workload, now)
			if state.Status != testCase.wantStatus || !sameCodes(codesOf(state.Reasons), testCase.wantCodes) {
				test.Errorf("%s、%v のはずが %s、%v でした", testCase.wantStatus, testCase.wantCodes, state.Status, codesOf(state.Reasons))
			}
			if state.SettledGeneration == nil || *state.SettledGeneration != 4 {
				test.Errorf("反映が終わるまで settled_generation は前のまま(4)のはずが %v でした", state.SettledGeneration)
			}
			if testCase.wantSince != nil && (state.UnreadySince == nil || !state.UnreadySince.Equal(*testCase.wantSince)) {
				test.Errorf("unready_since が %v のはずが %v でした", testCase.wantSince, state.UnreadySince)
			}
		})
	}
}

// timePointer は、時刻へのポインターを返す。
func timePointer(value time.Time) *time.Time { return &value }

// withNewPodAge は、新しい Instance(最後の Instance)が作られてからの時間を変える。
func withNewPodAge(observation WorkloadObservation, now time.Time, age time.Duration) WorkloadObservation {
	observation.Instances[2].PlacedAt = now.Add(-age)
	return observation
}

// withOldProblem は、古い版の Instance に問題を付ける。
func withOldProblem(observation WorkloadObservation, _ time.Time, problem InstanceProblem) WorkloadObservation {
	observation.Instances[0].Problems = []InstanceProblem{problem}
	return observation
}

// withTenantReady は、Tenant が ready かを変える。
func withTenantReady(workload Workload, ready bool) Workload {
	workload.TenantReady = ready
	return workload
}

// withObserved は、DB にある observed_generation を変える。
func withObserved(workload Workload, generation int64) Workload {
	workload.ObservedGeneration = &generation
	return workload
}

// withTimeout は、deploy_timeout_seconds を変える。
func withTimeout(workload Workload, seconds int) Workload {
	workload.DeployTimeoutSecs = seconds
	return workload
}

// withDeploymentProblem は、Deployment の条件から分かる理由を付ける。
func withDeploymentProblem(observation WorkloadObservation, code string) WorkloadObservation {
	observation.Problem = code
	return observation
}

// withDegraded は、DB に degraded と、前の理由が入っている(今の generation を見て判断した)状態にする。
func withDegraded(workload Workload, code string) Workload {
	status := WorkloadDegraded
	workload.Status = &status
	workload.Reasons = []Reason{{Code: code, Message: "m"}}
	return workload
}

// TestWorkloadObservation_JudgeTenantNotReady は、Tenant が ready になるまで、時間を測り始めないことを確かめる。
func TestWorkloadObservation_JudgeTenantNotReady(test *testing.T) {
	now := testNow()
	workload := withTenantReady(rolloutWorkload(nil), false)
	state := rollingObservation(now).Judge(workload, now)
	if state.UnreadySince != nil || state.Status != WorkloadProgressing || state.NeedsFailedInstances {
		test.Errorf("測り始めず、progressing のはずが %+v でした", state)
	}
	stale := now.Add(-time.Hour)
	timedOut := withTenantReady(rolloutWorkload(&stale), false)
	if got := rollingObservation(now).Judge(timedOut, now); got.Status != WorkloadDegraded || got.UnreadySince == nil || !got.UnreadySince.Equal(stale) {
		test.Errorf("同じ generation で測り始めが入っていれば、Tenant が一時的に ready でなくても測り続けるはずが %+v でした", got)
	}
}

// TestWorkloadObservation_JudgeStopping は、止める途中(count が 0 で、まだ stopped でない)を失敗にしないことを確かめる。
func TestWorkloadObservation_JudgeStopping(test *testing.T) {
	now := testNow()
	since := now.Add(-time.Hour)
	workload := rolloutWorkload(&since)
	workload.Count = 0
	observation := rollingObservation(now, InstanceProblem{Code: sharedmodel.ReasonOOMKilled, At: now})
	observation.DesiredInstances = 0
	state := observation.Judge(workload, now)
	if state.Status != WorkloadProgressing || len(state.Reasons) != 0 {
		test.Errorf("時間切れでも、理由があっても、止める途中は progressing で理由が空のはずが %+v でした", state)
	}
}

// TestWorkloadObservation_JudgeRolloutEnd は、入れ替えの終わりぎわ(全台が Ready で 10 秒たっていないだけ)を degraded にしないことを確かめる。
func TestWorkloadObservation_JudgeRolloutEnd(test *testing.T) {
	now := testNow()
	since := now.Add(-400 * time.Second)
	justReady := newPod(now)
	justReady.Ready, justReady.ReadySince = true, now.Add(-5*time.Second)
	observation := WorkloadObservation{
		Found: true, Generation: 5, ObservedGeneration: 5, DesiredInstances: 1, TemplateSpecVersion: 2, TotalInstances: 1, UpdatedInstances: 1,
		InstanceCount: 1, ReadyInstanceCount: 1, Instances: []InstanceObservation{justReady},
	}
	workload := rolloutWorkload(&since)
	workload.Count = 1
	if state := observation.Judge(workload, now); state.Status != WorkloadProgressing || !state.UnreadySince.Equal(since) || len(state.Reasons) != 0 {
		test.Errorf("時間切れを過ぎても、progressing のまま unready_since を保つはずが %+v でした", state)
	}
	// 古い版の Instance がまだ使えても(入れ替えの間は動き続ける)、同じ
	withOld := observation
	old := readyPod(now)
	old.SpecVersion = 1
	withOld.TotalInstances, withOld.Instances = 2, []InstanceObservation{old, justReady}
	if state := withOld.Judge(workload, now); state.Status != WorkloadProgressing {
		test.Errorf("古い版が使えても progressing のはずが %+v でした", state)
	}
	// Instance は 10 秒続いたのに、Deployment の数がまだ追いついていないだけなら、時間切れにしない。追いつかないままなら時間切れ
	lagging := observation
	held := justReady
	held.ReadySince = now.Add(-12 * time.Second)
	lagging.Instances = []InstanceObservation{held}
	if state := lagging.Judge(workload, now); state.Status != WorkloadProgressing {
		test.Errorf("数の遅れだけなら progressing のはずが %+v でした", state)
	}
	if state := lagging.Judge(workload, now.Add(8*time.Second)); state.Status != WorkloadDegraded {
		test.Errorf("20 秒たっても追いつかなければ degraded のはずが %+v でした", state)
	}
	// すでに時間切れで degraded なら、使えるようになるまで、理由(deploy_timeout)も残す(理由の無い degraded にしない)
	timedOut := withDegraded(workload, sharedmodel.ReasonDeployTimeout)
	if state := observation.Judge(timedOut, now); state.Status != WorkloadDegraded || !sameCodes(codesOf(state.Reasons), []string{sharedmodel.ReasonDeployTimeout}) {
		test.Errorf("degraded のまま、deploy_timeout が残るはずが %+v でした", state)
	}
	// 1 台でも Ready でなければ、時間切れ
	observation.Instances = []InstanceObservation{newPod(now)}
	if state := observation.Judge(workload, now); state.Status != WorkloadDegraded {
		test.Errorf("Ready でなければ degraded のはずが %+v でした", state)
	}
}

// TestWorkloadObservation_JudgeDegradedSticky は、一度 degraded にしたら、全台が使えるか generation が変わるまで degraded のままで、
// 待っても直らない理由は別の理由が見つかった回でも残ることを確かめる。
func TestWorkloadObservation_JudgeDegradedSticky(test *testing.T) {
	now := testNow()
	since := now.Add(-100 * time.Second)
	workload := withDegraded(rolloutWorkload(&since), sharedmodel.ReasonOOMKilled)
	state := rollingObservation(now, InstanceProblem{Code: sharedmodel.ReasonImagePullFailed}).Judge(workload, now)
	if state.Status != WorkloadDegraded || !sameCodes(codesOf(state.Reasons), []string{sharedmodel.ReasonOOMKilled, sharedmodel.ReasonImagePullFailed}) {
		test.Errorf("degraded のまま、oom_killed が残って image_pull_failed が足されるはずが %+v でした", state)
	}
	dup := rollingObservation(now, InstanceProblem{Code: sharedmodel.ReasonOOMKilled, At: now}).Judge(workload, now)
	if !sameCodes(codesOf(dup.Reasons), []string{sharedmodel.ReasonOOMKilled}) {
		test.Errorf("同じ code は 1 つのはずが %v でした", codesOf(dup.Reasons))
	}
	// 全台が使えるようになれば running に戻り、理由は空
	healthy := rollingObservation(now)
	healthy.TotalInstances, healthy.UpdatedInstances, healthy.AvailableInstances, healthy.DesiredInstances = 2, 2, 2, 2
	healthy.Instances = []InstanceObservation{readyPod(now), readyPod(now)}
	if back := healthy.Judge(workload, now); back.Status != WorkloadRunning || len(back.Reasons) != 0 {
		test.Errorf("running に戻るはずが %+v でした", back)
	}
	// generation が変われば引き継がない
	if fresh := rollingObservation(now).Judge(withObserved(workload, 4), now); fresh.Status != WorkloadProgressing || len(fresh.Reasons) != 0 {
		test.Errorf("generation が変われば引き継がないはずが %+v でした", fresh)
	}
}
