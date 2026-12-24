package model

import (
	"testing"
	"time"

	sharedmodel "github.com/launchs-org/shared/model"
)

// settledWorkload は、反映が終わった(settled_generation が generation と同じ)、版 2 の 2 台の Workload。
func settledWorkload(since *time.Time) Workload {
	generation := int64(5)
	status := WorkloadRunning
	return Workload{
		Count: 2, SpecVersion: 2, Generation: 5, TenantReady: true, DeployTimeoutSecs: 300, ObservedGeneration: &generation,
		SettledGeneration: &generation, UnreadySince: since, ObservedSpecVersion: intPointer(2), Status: &status,
	}
}

// steadyObservation は、2 台とも今の版で、10 秒を過ぎて使える様子。pods を差し替えて、足りない状態を作る。
func steadyObservation(now time.Time, pods ...InstanceObservation) WorkloadObservation {
	if pods == nil {
		pods = []InstanceObservation{readyPod(now), readyPod(now)}
	}
	ready := 0
	for _, instance := range pods {
		if instance.Ready {
			ready++
		}
	}
	return WorkloadObservation{
		Found: true, Generation: 5, ObservedGeneration: 5, DesiredInstances: 2, TemplateSpecVersion: 2,
		TotalInstances: len(pods), UpdatedInstances: len(pods), AvailableInstances: ready, InstanceCount: len(pods), ReadyInstanceCount: ready, Instances: pods,
	}
}

// TestWorkloadObservation_JudgeSettled は、反映が終わった後の判断(足りない状態が 60 秒続いたら degraded、直れば running)を確かめる。
func TestWorkloadObservation_JudgeSettled(test *testing.T) {
	now := testNow()
	justReady := readyPod(now)
	justReady.ReadySince = now.Add(-9 * time.Second)
	oom := InstanceProblem{Code: sharedmodel.ReasonOOMKilled, At: now.Add(-20 * time.Second)}
	cases := []struct {
		name       string
		workload   Workload
		observe    WorkloadObservation
		wantStatus string
		wantCodes  []string
		wantSince  *time.Time
	}{
		{"使える数が count なら running で、unready_since は NULL", settledWorkload(timePointer(now.Add(-time.Hour))), steadyObservation(now), WorkloadRunning, []string{}, nil},
		{"足りなくなった最初の回は、running のまま unready_since を今にする", settledWorkload(nil), steadyObservation(now, readyPod(now), newPod(now)), WorkloadRunning, []string{}, &now},
		{"足りない状態が 59 秒続いても running のまま(unready_since は動かさない)", settledWorkload(timePointer(now.Add(-59 * time.Second))), steadyObservation(now, readyPod(now), newPod(now)),
			WorkloadRunning, []string{}, timePointer(now.Add(-59 * time.Second))},
		{"ちょうど 60 秒で degraded と instances_unavailable", settledWorkload(timePointer(now.Add(-60 * time.Second))), steadyObservation(now, readyPod(now), newPod(now)),
			WorkloadDegraded, []string{sharedmodel.ReasonInstancesUnavailable}, timePointer(now.Add(-60 * time.Second))},
		{"全台が Ready で、10 秒たっていないだけなら、60 秒を過ぎても running のまま(unready_since を保つ)", settledWorkload(timePointer(now.Add(-61 * time.Second))), steadyObservation(now, readyPod(now), justReady),
			WorkloadRunning, []string{}, timePointer(now.Add(-61 * time.Second))},
		{"同じ状況で degraded だった行は、degraded と理由を保つ", withDegraded(settledWorkload(timePointer(now.Add(-61*time.Second))), sharedmodel.ReasonOOMKilled), steadyObservation(now, readyPod(now), justReady),
			WorkloadDegraded, []string{sharedmodel.ReasonOOMKilled}, timePointer(now.Add(-61 * time.Second))},
		{"Ready でない Pod が 1 台あれば、10 秒の待ちとは言えず degraded", settledWorkload(timePointer(now.Add(-61 * time.Second))), steadyObservation(now, readyPod(now), newPod(now)),
			WorkloadDegraded, []string{sharedmodel.ReasonInstancesUnavailable}, timePointer(now.Add(-61 * time.Second))},
		{"理由は instances_unavailable より前に並ぶ(OOMKilled の後に落ち続けている)", settledWorkload(timePointer(now.Add(-61 * time.Second))), steadyObservation(now, readyPod(now), newPod(now, oom)),
			WorkloadDegraded, []string{sharedmodel.ReasonOOMKilled, sharedmodel.ReasonInstancesUnavailable}, timePointer(now.Add(-61 * time.Second))},
		{"昔の OOMKilled(足りなくなる 60 秒より前)は理由にしない", settledWorkload(timePointer(now.Add(-61 * time.Second))),
			steadyObservation(now, readyPod(now), newPod(now, InstanceProblem{Code: sharedmodel.ReasonOOMKilled, At: now.Add(-200 * time.Second)})),
			WorkloadDegraded, []string{sharedmodel.ReasonInstancesUnavailable}, timePointer(now.Add(-61 * time.Second))},
		{"degraded の間に、理由が見つからない回は、前の理由を引き継ぐ", withDegraded(settledWorkload(timePointer(now.Add(-120*time.Second))), sharedmodel.ReasonOOMKilled),
			steadyObservation(now, readyPod(now), newPod(now)), WorkloadDegraded, []string{sharedmodel.ReasonOOMKilled, sharedmodel.ReasonInstancesUnavailable}, timePointer(now.Add(-120 * time.Second))},
		{"直れば running に戻り、reasons は空で unready_since が NULL", withDegraded(settledWorkload(timePointer(now.Add(-120*time.Second))), sharedmodel.ReasonOOMKilled),
			steadyObservation(now), WorkloadRunning, []string{}, nil},
		{"ノードの追い出し(evicted)を、読んだ Pod から理由にする", settledWorkload(timePointer(now.Add(-61 * time.Second))),
			steadyObservation(now, readyPod(now), failedPod(now)), WorkloadDegraded, []string{sharedmodel.ReasonEvicted, sharedmodel.ReasonInstancesUnavailable}, timePointer(now.Add(-61 * time.Second))},
		{"入れ替えが続いている間(古いひな形の Pod が残っている)は、60 秒でなく deploy_timeout_seconds を使う", settledWorkload(timePointer(now.Add(-100 * time.Second))),
			replacing(steadyObservation(now, readyPod(now), newPod(now))), WorkloadRunning, []string{}, timePointer(now.Add(-100 * time.Second))},
		{"入れ替えが続いて deploy_timeout_seconds を過ぎたら degraded", settledWorkload(timePointer(now.Add(-300 * time.Second))),
			replacing(steadyObservation(now, readyPod(now), newPod(now))), WorkloadDegraded, []string{sharedmodel.ReasonInstancesUnavailable}, timePointer(now.Add(-300 * time.Second))},
		{"count が 0 で Pod が無ければ stopped", stoppedWorkload(), WorkloadObservation{Found: true, Generation: 5, ObservedGeneration: 5, TemplateSpecVersion: 2},
			WorkloadStopped, []string{}, nil},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			state := testCase.observe.Judge(testCase.workload, now)
			if state.Status != testCase.wantStatus || !sameCodes(codesOf(state.Reasons), testCase.wantCodes) {
				test.Errorf("%s、%v のはずが %s、%v でした", testCase.wantStatus, testCase.wantCodes, state.Status, codesOf(state.Reasons))
			}
			if (testCase.wantSince == nil) != (state.UnreadySince == nil) || (state.UnreadySince != nil && !state.UnreadySince.Equal(*testCase.wantSince)) {
				test.Errorf("unready_since が %v のはずが %v でした", testCase.wantSince, state.UnreadySince)
			}
		})
	}
}

// failedPod は、追い出された Instance。
func failedPod(now time.Time) InstanceObservation {
	return InstanceObservation{SpecVersion: 2, PlacedAt: now.Add(-time.Hour), Problems: []InstanceProblem{{Code: sharedmodel.ReasonEvicted, At: now.Add(-30 * time.Second)}}}
}

// replacing は、更新済みの数が count に足りず、入れ替えが続いている様子にする。
func replacing(observation WorkloadObservation) WorkloadObservation {
	observation.TotalInstances, observation.UpdatedInstances = 2, 1
	return observation
}

// stoppedWorkload は、反映が終わった、count が 0 の Workload。
func stoppedWorkload() Workload {
	workload := settledWorkload(nil)
	workload.Count = 0
	return workload
}

// TestWorkloadObservation_JudgeStable は、同じ入力から同じ判断になることと、再起動した watcher が測り直さないことを確かめる。
func TestWorkloadObservation_JudgeStable(test *testing.T) {
	now := testNow()
	since := now.Add(-45 * time.Second)
	workload := settledWorkload(&since)
	observation := steadyObservation(now, readyPod(now), newPod(now))
	first := observation.Judge(workload, now)
	if first.UnreadySince == nil || !first.UnreadySince.Equal(since) {
		test.Fatalf("途中から始めても、DB の unready_since を動かさないはずが %v でした", first.UnreadySince)
	}
	workload.ReadyCount, workload.Reasons = intPointer(1), []Reason{}
	if again := observation.Judge(workload, now); !workload.Matches(first) || !workload.Matches(again) {
		test.Error("同じ状態は DB と一致して、書かないはずです")
	}
	later := observation.Judge(workload, now.Add(5*time.Second))
	if !workload.Matches(later) {
		test.Error("時間が進んでも、変わらない判断は書かない(毎回違う値を書かない)はずです")
	}
}

// TestWorkloadObservation_JudgeRestart は、再起動の途中(古い注釈の Instance が準備できている)が running にならないことと、終わったら running になることを確かめる。
func TestWorkloadObservation_JudgeRestart(test *testing.T) {
	now := testNow()
	workload := rolloutWorkload(nil)
	workload.SpecVersion, workload.RestartGeneration = 2, 3
	observation := steadyObservation(now)
	observation.TemplateRestartGeneration = 2
	observation.UpdatedInstances = 0
	if state := observation.Judge(workload, now); state.Status != WorkloadProgressing || state.SettledGeneration == nil || *state.SettledGeneration != 4 {
		test.Errorf("古い注釈の間は progressing のはずが %+v でした", state)
	}
	// 数がすべて合っていても、ひな形の注釈が古ければ(Deployment の status が追いつく前など)running にしない
	observation.UpdatedInstances = 2
	if state := observation.Judge(workload, now); state.Status != WorkloadProgressing {
		test.Errorf("ひな形の注釈が古ければ progressing のはずが %+v でした", state)
	}
	observation.TemplateRestartGeneration = 3
	state := observation.Judge(workload, now)
	if state.Status != WorkloadRunning || *state.SettledGeneration != 5 || state.UnreadySince != nil {
		test.Errorf("入れ替えが終われば running で settled_generation が進むはずが %+v でした", state)
	}
	instance := readyPod(now)
	instance.RestartGeneration = 2
	if instance.isCurrent(workload) {
		test.Error("古い再起動の回数の Pod は、今の Instance ではないはずです")
	}
}

// TestWorkload_ReadinessFailing は、readiness が通らない理由を付ける時刻の境界(30 秒と、猶予 + 間隔 × 回数の長い方)を確かめる。
func TestWorkload_ReadinessFailing(test *testing.T) {
	now := testNow()
	cases := []struct {
		name       string
		readiness  *ReadinessCheck
		startedAgo time.Duration
		ready      bool
		want       bool
	}{
		{"確かめない Workload は付けない", nil, time.Hour, false, false},
		{"動き始めて 30 秒ちょうどは付けない(既定の確認は 10 × 3 = 30 秒)", &ReadinessCheck{PeriodSeconds: 10, FailureThreshold: 3}, 30 * time.Second, false, false},
		{"30 秒を過ぎたら付ける", &ReadinessCheck{PeriodSeconds: 10, FailureThreshold: 3}, 31 * time.Second, false, true},
		{"猶予 + 間隔 × 回数が 30 秒より長ければ、それを過ぎるまで付けない", &ReadinessCheck{InitialDelaySeconds: 60, PeriodSeconds: 10, FailureThreshold: 3}, 90 * time.Second, false, false},
		{"それを過ぎたら付ける", &ReadinessCheck{InitialDelaySeconds: 60, PeriodSeconds: 10, FailureThreshold: 3}, 91 * time.Second, false, true},
		{"準備ができていれば付けない", &ReadinessCheck{PeriodSeconds: 10, FailureThreshold: 3}, time.Hour, true, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			workload := Workload{Readiness: testCase.readiness}
			instance := InstanceObservation{Ready: testCase.ready, StartedAt: now.Add(-testCase.startedAgo)}
			if got := workload.readinessFailing(instance, now); got != testCase.want {
				test.Errorf("%v のはずが %v でした", testCase.want, got)
			}
		})
	}
	test.Run("動き始めていない(待ち)なら付けない", func(test *testing.T) {
		if (Workload{Readiness: &ReadinessCheck{PeriodSeconds: 10, FailureThreshold: 3}}).readinessFailing(InstanceObservation{}, now) {
			test.Error("付けないはずです")
		}
	})
}

// TestReason_Order は、理由が大事な順に並び、同じ code が1つにまとまり、知らない code が入らないことを確かめる。
func TestReason_Order(test *testing.T) {
	got := codesOf(orderReasons([]string{
		sharedmodel.ReasonInstancesUnavailable, sharedmodel.ReasonCrashLoop, sharedmodel.ReasonOOMKilled, sharedmodel.ReasonCrashLoop, "unknown",
		sharedmodel.ReasonDeployTimeout, sharedmodel.ReasonImagePullFailed, sharedmodel.ReasonQuotaExceeded,
	}))
	want := []string{
		sharedmodel.ReasonOOMKilled, sharedmodel.ReasonQuotaExceeded, sharedmodel.ReasonImagePullFailed, sharedmodel.ReasonCrashLoop,
		sharedmodel.ReasonDeployTimeout, sharedmodel.ReasonInstancesUnavailable,
	}
	if !sameCodes(got, want) {
		test.Errorf("%v のはずが %v でした", want, got)
	}
	for _, reason := range orderReasons([]string{sharedmodel.ReasonCrashLoop}) {
		if reason.Message == "" {
			test.Error("決まった日本語の文が付くはずです")
		}
	}
}

// TestWorkloadObservation_JudgeSettledLimit は、反映の後の足りない状態の期限が、本当に入れ替えの途中のときだけ deploy_timeout_seconds になることを確かめる。
func TestWorkloadObservation_JudgeSettledLimit(test *testing.T) {
	now := testNow()
	since := timePointer(now.Add(-100 * time.Second))
	short := func() WorkloadObservation { return steadyObservation(now, readyPod(now), newPod(now)) }
	cases := []struct {
		name    string
		observe WorkloadObservation
		want    string
	}{
		{"単に足りない(入れ替えではない)なら 60 秒", short(), WorkloadDegraded},
		{"Deployment が無ければ 60 秒", WorkloadObservation{TotalInstances: 2, UpdatedInstances: 1}, WorkloadDegraded},
		{"作れない(ReplicaFailure)なら、入れ替えの数があっても 60 秒", withDeploymentProblem(replacing(short()), sharedmodel.ReasonQuotaExceeded), WorkloadDegraded},
		{"controller が最新の世代をまだ見ていなければ、入れ替えの途中", staleGeneration(short()), WorkloadRunning},
		{"古いひな形の Pod が残っていれば、入れ替えの途中", replacing(short()), WorkloadRunning},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if state := testCase.observe.Judge(settledWorkload(since), now); state.Status != testCase.want {
				test.Errorf("%s のはずが %s でした", testCase.want, state.Status)
			}
		})
	}
}

// TestWorkloadObservation_JudgeSettledShortTimeout は、deploy_timeout_seconds が短くても、入れ替えの途中を 60 秒より早く失敗にしないことを確かめる。
func TestWorkloadObservation_JudgeSettledShortTimeout(test *testing.T) {
	now := testNow()
	observation := replacing(steadyObservation(now, readyPod(now), newPod(now)))
	workload := withTimeout(settledWorkload(timePointer(now.Add(-59*time.Second))), 30)
	if state := observation.Judge(workload, now); state.Status != WorkloadRunning {
		test.Errorf("59 秒では running のはずが %+v でした", state)
	}
	if state := observation.Judge(workload, now.Add(time.Second)); state.Status != WorkloadDegraded {
		test.Errorf("60 秒で degraded のはずが %+v でした", state)
	}
}

// staleGeneration は、Deployment の controller が最新の世代を見ていない様子にする。
func staleGeneration(observation WorkloadObservation) WorkloadObservation {
	observation.ObservedGeneration = observation.Generation - 1
	return observation
}

// TestWorkloadObservation_JudgeSettledSticky は、反映の後に一度 degraded にしたら、入れ替えが始まって期限が伸びても、
// 使える数が count に戻るまで degraded のままで、理由(instances_unavailable を含む)を引き継ぐことを確かめる。
func TestWorkloadObservation_JudgeSettledSticky(test *testing.T) {
	now := testNow()
	workload := withDegraded(settledWorkload(timePointer(now.Add(-70*time.Second))), sharedmodel.ReasonOOMKilled)
	workload.Reasons = append(workload.Reasons, Reason{Code: sharedmodel.ReasonInstancesUnavailable, Message: "m"})
	state := replacing(steadyObservation(now, readyPod(now), newPod(now))).Judge(workload, now)
	if state.Status != WorkloadDegraded || !sameCodes(codesOf(state.Reasons), []string{sharedmodel.ReasonOOMKilled, sharedmodel.ReasonInstancesUnavailable}) {
		test.Errorf("degraded のまま、理由を引き継ぐはずが %s、%v でした", state.Status, codesOf(state.Reasons))
	}
	if back := steadyObservation(now).Judge(workload, now); back.Status != WorkloadRunning || len(back.Reasons) != 0 {
		test.Errorf("使える数が戻れば running のはずが %+v でした", back)
	}
}
