package model

import (
	"testing"
	"time"

	"github.com/launchs-org/watcher/base/rule"
)

// testNow は、判断のテストで使う、決めた時刻。
func testNow() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) }

// intPointer は、値へのポインターを返す(テストの表を短く書くため)。
func intPointer(value int) *int { return &value }

// readyObservation は、2台とも今の版で使える状態の様子を返す。ここから1項目ずつ変えて、判断を確かめる。
func readyObservation() WorkloadObservation {
	return WorkloadObservation{
		DeploymentFound: true, Generation: 3, ObservedGeneration: 3, SpecReplicas: 2, TemplateSpecVersion: 1,
		Replicas: 2, UpdatedReplicas: 2, AvailableReplicas: 2, InstanceCount: 2, ReadyInstanceCount: 2,
	}
}

// TestWorkloadObservation_Judge は、様子から status、ready_count、observed_spec_version、observed_generation が決まることを確かめる。
func TestWorkloadObservation_Judge(test *testing.T) {
	two := Workload{Count: 2, SpecVersion: 1, Generation: 7}
	cases := []struct {
		name         string
		workload     Workload
		mutate       func(observation *WorkloadObservation)
		wantStatus   string
		wantObserved *int
		wantReady    int
	}{
		{"全台が今の版で使えれば running で、反映済みの版が今の版になる", two, nil, WorkloadRunning, intPointer(1), 2},
		{"一部だけ使えるなら progressing で、反映済みの版は変わらない", two,
			func(observation *WorkloadObservation) {
				observation.AvailableReplicas, observation.ReadyInstanceCount = 1, 1
			}, WorkloadProgressing, nil, 1},
		{"Deployment の controller が古い世代を見ている間は progressing(status の数が古い)", two,
			func(observation *WorkloadObservation) { observation.ObservedGeneration = 2 }, WorkloadProgressing, nil, 2},
		{"Pod のひな形が今の版でなければ progressing", two,
			func(observation *WorkloadObservation) { observation.TemplateSpecVersion = 0 }, WorkloadProgressing, nil, 2},
		{"replicas が count でなければ progressing(作っている途中の replicas 0)", two,
			func(observation *WorkloadObservation) {
				observation.SpecReplicas, observation.Replicas, observation.UpdatedReplicas, observation.AvailableReplicas = 0, 0, 0, 0
				observation.InstanceCount, observation.ReadyInstanceCount = 0, 0
			}, WorkloadProgressing, nil, 0},
		{"デプロイの直後(版は 2 だが、ひな形も全台も古い版 1 のまま、全台が使える)でも running にしない",
			Workload{Count: 2, SpecVersion: 2, Generation: 8},
			func(observation *WorkloadObservation) { observation.UpdatedReplicas = 0 }, WorkloadProgressing, nil, 2},
		{"巻き戻しの直後(版は 1 に戻ったが、ひな形は新しい版 2 のまま、全台が使える)でも running にしない",
			Workload{Count: 2, SpecVersion: 1, Generation: 9},
			func(observation *WorkloadObservation) { observation.TemplateSpecVersion = 2 }, WorkloadProgressing, nil, 2},
		{"ローリング更新の途中(新旧の Pod が混ざり、全体の数が count を超える)は running にしない",
			Workload{Count: 2, SpecVersion: 2, Generation: 8},
			func(observation *WorkloadObservation) {
				observation.TemplateSpecVersion, observation.UpdatedReplicas, observation.Replicas, observation.InstanceCount = 2, 1, 3, 3
			}, WorkloadProgressing, nil, 2},
		{"更新済みの数が足りなければ progressing", two,
			func(observation *WorkloadObservation) { observation.UpdatedReplicas = 1 }, WorkloadProgressing, nil, 2},
		{"全体の数が count より多い(古い Pod が残っている)なら progressing", two,
			func(observation *WorkloadObservation) { observation.Replicas = 3 }, WorkloadProgressing, nil, 2},
		{"Deployment が無ければ progressing", two,
			func(observation *WorkloadObservation) { *observation = WorkloadObservation{} }, WorkloadProgressing, nil, 0},
		{"count が 0 で Pod が1つも無ければ stopped で、反映済みの版が今の版になる", Workload{Count: 0, SpecVersion: 1, Generation: 7},
			func(observation *WorkloadObservation) {
				*observation = WorkloadObservation{DeploymentFound: true, Generation: 3, ObservedGeneration: 3, TemplateSpecVersion: 1}
			}, WorkloadStopped, intPointer(1), 0},
		{"count が 0 でも、消えている途中の Pod が残っていれば progressing", Workload{Count: 0, SpecVersion: 1, Generation: 7},
			func(observation *WorkloadObservation) {
				*observation = WorkloadObservation{DeploymentFound: true, Generation: 3, ObservedGeneration: 3, InstanceCount: 1}
			}, WorkloadProgressing, nil, 0},
		{"count が 0 で、Deployment の replicas がまだ残っていれば(これから Pod が作られる)progressing", Workload{Count: 0, SpecVersion: 1, Generation: 7},
			func(observation *WorkloadObservation) {
				*observation = WorkloadObservation{DeploymentFound: true, SpecReplicas: 2}
			}, WorkloadProgressing, nil, 0},
		{"count が 0 で Deployment がまだ無くても stopped(runner が最初に返す状態と同じ)", Workload{Count: 0, SpecVersion: 1, Generation: 7},
			func(observation *WorkloadObservation) { *observation = WorkloadObservation{} }, WorkloadStopped, intPointer(1), 0},
		{"count が 0 でも、Deployment の controller が古い世代を見ている間は progressing", Workload{Count: 0, SpecVersion: 1, Generation: 7},
			func(observation *WorkloadObservation) {
				*observation = WorkloadObservation{DeploymentFound: true, Generation: 3, ObservedGeneration: 2}
			}, WorkloadProgressing, nil, 0},
		{"replicas が合わないだけでは running にしない(他の数がすべて count でも)", two,
			func(observation *WorkloadObservation) { observation.SpecReplicas = 3 }, WorkloadProgressing, nil, 2},
		{"count が 0 でも、Pod のひな形が今の版でなければ stopped にしない(反映済みの版を進めない)", Workload{Count: 0, SpecVersion: 2, Generation: 7},
			func(observation *WorkloadObservation) {
				*observation = WorkloadObservation{DeploymentFound: true, Generation: 3, ObservedGeneration: 3, TemplateSpecVersion: 1}
			}, WorkloadProgressing, nil, 0},
		{"count が 1 以上で Pod が無ければ stopped にしない", Workload{Count: 1, SpecVersion: 1, Generation: 7},
			func(observation *WorkloadObservation) { *observation = WorkloadObservation{DeploymentFound: true} }, WorkloadProgressing, nil, 0},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			observation := readyObservation()
			if testCase.mutate != nil {
				testCase.mutate(&observation)
			}
			state := observation.Judge(testCase.workload, testNow())
			if state.Status != testCase.wantStatus || state.ReadyCount != testCase.wantReady {
				test.Errorf("%s、ready %d のはずが %s、%d でした", testCase.wantStatus, testCase.wantReady, state.Status, state.ReadyCount)
			}
			if (state.ObservedSpecVersion == nil) != (testCase.wantObserved == nil) ||
				(state.ObservedSpecVersion != nil && *state.ObservedSpecVersion != *testCase.wantObserved) {
				test.Errorf("反映済みの版が %v のはずが %v でした", testCase.wantObserved, state.ObservedSpecVersion)
			}
			if state.ObservedGeneration != testCase.workload.Generation {
				test.Errorf("observed_generation は判断に使った行の generation(%d)のはずが %d でした", testCase.workload.Generation, state.ObservedGeneration)
			}
		})
	}
}

// TestWorkloadObservation_JudgeKeepsObservedVersion は、反映が終わっていないとき、すでに DB にある反映済みの版を変えないことを確かめる。
func TestWorkloadObservation_JudgeKeepsObservedVersion(test *testing.T) {
	workload := Workload{Count: 2, SpecVersion: 2, Generation: 1, ObservedSpecVersion: intPointer(1)}
	state := readyObservation().Judge(workload, testNow()) // 版が 2 で、Pod のひな形は 1 なので反映中
	if state.Status != WorkloadProgressing || state.ObservedSpecVersion == nil || *state.ObservedSpecVersion != 1 {
		test.Errorf("progressing で、反映済みの版は 1 のままのはずが %+v でした", state)
	}
}

// TestWorkload_Matches は、DB にある状態が判断と同じときだけ「書かない」と判断することを確かめる。
func TestWorkload_Matches(test *testing.T) {
	status, generation := WorkloadRunning, int64(7)
	settled, since := int64(7), testNow().Add(-time.Minute)
	base := Workload{
		Status: &status, ReadyCount: intPointer(2), ObservedGeneration: &generation, ObservedSpecVersion: intPointer(1),
		SettledGeneration: &settled, UnreadySince: &since, Reasons: []Reason{{Code: "crash_loop", Message: "m"}},
	}
	state := WorkloadState{
		Status: WorkloadRunning, ReadyCount: 2, ObservedSpecVersion: intPointer(1), ObservedGeneration: 7,
		SettledGeneration: &settled, UnreadySince: &since, Reasons: []Reason{{Code: "crash_loop", Message: "m"}},
	}
	if !base.Matches(state) {
		test.Fatal("同じなら一致するはずです")
	}
	cases := []struct {
		name   string
		mutate func(workload *Workload, state *WorkloadState)
	}{
		{"status が違う", func(_ *Workload, state *WorkloadState) { state.Status = WorkloadProgressing }},
		{"まだ一度も見ていない(status が NULL)", func(workload *Workload, _ *WorkloadState) { workload.Status = nil }},
		{"ready_count が違う", func(_ *Workload, state *WorkloadState) { state.ReadyCount = 1 }},
		{"observed_generation が違う", func(_ *Workload, state *WorkloadState) { state.ObservedGeneration = 8 }},
		{"observed_spec_version が違う", func(_ *Workload, state *WorkloadState) { state.ObservedSpecVersion = intPointer(2) }},
		{"observed_spec_version が NULL と値", func(workload *Workload, _ *WorkloadState) { workload.ObservedSpecVersion = nil }},
		{"reasons の中身が違う", func(_ *Workload, state *WorkloadState) { state.Reasons[0].Code = "oom_killed" }},
		{"reasons の数が違う", func(_ *Workload, state *WorkloadState) { state.Reasons = nil }},
		{"settled_generation が違う", func(_ *Workload, state *WorkloadState) { other := int64(8); state.SettledGeneration = &other }},
		{"settled_generation が NULL と値", func(workload *Workload, _ *WorkloadState) { workload.SettledGeneration = nil }},
		{"unready_since が違う", func(_ *Workload, state *WorkloadState) { other := since.Add(time.Second); state.UnreadySince = &other }},
		{"unready_since が NULL と値", func(_ *Workload, state *WorkloadState) { state.UnreadySince = nil }},
	}
	for _, testCase := range cases {
		test.Run(testCase.name+"なら一致しない", func(test *testing.T) {
			workload, changed := base, state
			changed.Reasons = append([]Reason{}, state.Reasons...)
			testCase.mutate(&workload, &changed)
			if workload.Matches(changed) {
				test.Error("一致しないはずです")
			}
		})
	}
}

// TestWorkload_Action は、Tenant が削除中なら何もせず、削除を受け付けていれば消え終わりを見ることを確かめる。
func TestWorkload_Action(test *testing.T) {
	cases := []struct {
		name     string
		workload Workload
		want     rule.Action
	}{
		{"通常は状態を見る", Workload{}, rule.ActionObserve},
		{"削除を受け付けていれば消え終わりを見る", Workload{DeleteRequested: true}, rule.ActionFinishDelete},
		{"Tenant が削除中なら何もしない", Workload{DeleteRequested: true, TenantDeleting: true}, rule.ActionSkip},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := testCase.workload.Action(); got != testCase.want {
				test.Errorf("%v のはずが %v でした", testCase.want, got)
			}
		})
	}
}
