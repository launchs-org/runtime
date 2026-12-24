package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/workload/model"
)

// fakeWorkloadStore は、決めた Workload を返し、書いたものを記録する WorkloadStore の偽物。
type fakeWorkloadStore struct {
	workloads []model.Workload
	err       error
	updated   map[sharedmodel.WorkloadID]model.WorkloadState
	deleted   []sharedmodel.WorkloadID
	events    []*model.WorkloadEvent // 状態と一緒に渡された履歴(無ければ nil)
}

// List は、決めた Workload かエラーを返す。
func (fake *fakeWorkloadStore) List(context.Context, ...sharedmodel.WorkloadID) ([]model.Workload, error) {
	return fake.workloads, fake.err
}

// UpdateState は、書いた状態を記録する。
func (fake *fakeWorkloadStore) UpdateState(_ context.Context, id sharedmodel.WorkloadID, state model.WorkloadState, event *model.WorkloadEvent) error {
	fake.events = append(fake.events, event)
	if fake.updated == nil {
		fake.updated = map[sharedmodel.WorkloadID]model.WorkloadState{}
	}
	fake.updated[id] = state
	return nil
}

// Delete は、消した行を記録する。
func (fake *fakeWorkloadStore) Delete(_ context.Context, id sharedmodel.WorkloadID) error {
	fake.deleted = append(fake.deleted, id)
	return nil
}

// fakeWorkloadObserver は、Workload ごとに決めた様子かエラーを返す WorkloadObserver の偽物。
type fakeWorkloadObserver struct {
	observations map[sharedmodel.WorkloadID]model.WorkloadObservation
	failOn       sharedmodel.WorkloadID
	observed     []sharedmodel.WorkloadID
	failedPods   []model.InstanceObservation // 足りていないときに別に読む、追い出された Instance
	failedReads  int
	failedErr    error
}

// ObserveFailedInstances は、決めた Instance を返し、読んだ回数を記録する。
func (fake *fakeWorkloadObserver) ObserveFailedInstances(context.Context, model.Workload) ([]model.InstanceObservation, error) {
	fake.failedReads++
	return fake.failedPods, fake.failedErr
}

// fixedNow は、決めた時刻を返す時計を作る。
func fixedNow() func() time.Time {
	return func() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) }
}

// ObserveWorkload は、決めた様子を返し、読んだ Workload を記録する。
func (fake *fakeWorkloadObserver) ObserveWorkload(_ context.Context, workload model.Workload) (model.WorkloadObservation, error) {
	fake.observed = append(fake.observed, workload.ID)
	if workload.ID == fake.failOn {
		return model.WorkloadObservation{}, errors.New("Kubernetes に届きません")
	}
	return fake.observations[workload.ID], nil
}

// usablePod は、今の版(1)で、準備ができて 1 時間たった Instance。
func usablePod() model.InstanceObservation {
	return model.InstanceObservation{SpecVersion: 1, Ready: true, ReadySince: fixedNow()().Add(-time.Hour)}
}

// runningObservation は、2台が今の版で使える様子。
func runningObservation() model.WorkloadObservation {
	return model.WorkloadObservation{
		Found: true, Generation: 1, ObservedGeneration: 1, DesiredInstances: 2, TemplateSpecVersion: 1,
		TotalInstances: 2, UpdatedInstances: 2, AvailableInstances: 2, InstanceCount: 2, ReadyInstanceCount: 2,
		Instances: []model.InstanceObservation{usablePod(), usablePod()},
	}
}

// TestWorkloadStep_RunWritesJudgedState は、判断した状態を、行を読んだときの generation つきで書くことと、同じなら書かないことを確かめる。
func TestWorkloadStep_RunWritesJudgedState(test *testing.T) {
	store := &fakeWorkloadStore{workloads: []model.Workload{{ID: "a", Count: 2, SpecVersion: 1, Generation: 5}}}
	observer := &fakeWorkloadObserver{observations: map[sharedmodel.WorkloadID]model.WorkloadObservation{"a": runningObservation()}}
	step := NewWorkloadStep(store, observer, fixedNow())
	if err := step.Run(test.Context()); err != nil {
		test.Fatal(err)
	}
	state, written := store.updated["a"]
	if !written || state.Status != model.WorkloadRunning || state.ReadyCount != 2 || state.ObservedGeneration != 5 ||
		state.SettledGeneration == nil || *state.SettledGeneration != 5 || state.ObservedSpecVersion == nil || *state.ObservedSpecVersion != 1 {
		test.Fatalf("running、ready 2、反映済みの版 1、generation 5 を書くはずが %+v でした", state)
	}

	// DB が同じ状態になった後は、書かない
	status, generation, ready, version := model.WorkloadRunning, int64(5), 2, 1
	settled := int64(5)
	store = &fakeWorkloadStore{workloads: []model.Workload{{
		ID: "a", Count: 2, SpecVersion: 1, Generation: 5,
		Status: &status, Reasons: []model.Reason{}, ReadyCount: &ready, ObservedGeneration: &generation, ObservedSpecVersion: &version,
		SettledGeneration: &settled,
	}}}
	if err := NewWorkloadStep(store, observer, fixedNow()).Run(test.Context()); err != nil || len(store.updated) != 0 {
		test.Errorf("同じなら書かないはずが %v、%v でした", store.updated, err)
	}
}

// TestWorkloadStep_RunDelete は、削除を受け付けた行を、Deployment が無いときだけ消すことを確かめる。
func TestWorkloadStep_RunDelete(test *testing.T) {
	cases := []struct {
		name       string
		observer   *fakeWorkloadObserver
		workload   model.Workload
		wantDelete bool
		wantErr    bool
	}{
		{"Deployment が無ければ行を消す", &fakeWorkloadObserver{}, model.Workload{ID: "a", DeleteRequested: true}, true, false},
		{"Deployment が残っていれば行を残す", &fakeWorkloadObserver{observations: map[sharedmodel.WorkloadID]model.WorkloadObservation{"a": {Found: true}}},
			model.Workload{ID: "a", DeleteRequested: true}, false, false},
		{"Deployment が無くても、動いている Pod が残っていれば行を残す", &fakeWorkloadObserver{observations: map[sharedmodel.WorkloadID]model.WorkloadObservation{"a": {InstanceCount: 1}}},
			model.Workload{ID: "a", DeleteRequested: true}, false, false},
		{"読めなければ行を残し、失敗を返す", &fakeWorkloadObserver{failOn: "a"}, model.Workload{ID: "a", DeleteRequested: true}, false, true},
		{"Tenant が削除中なら、読みもせず、消しもしない", &fakeWorkloadObserver{}, model.Workload{ID: "a", DeleteRequested: true, TenantDeleting: true}, false, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			store := &fakeWorkloadStore{workloads: []model.Workload{testCase.workload}}
			err := NewWorkloadStep(store, testCase.observer, fixedNow()).Run(test.Context())
			if (err != nil) != testCase.wantErr {
				test.Errorf("失敗が %v のはずが %v でした", testCase.wantErr, err)
			}
			if deleted := len(store.deleted) == 1; deleted != testCase.wantDelete {
				test.Errorf("行を消すかが %v のはずが %v でした", testCase.wantDelete, store.deleted)
			}
			if len(store.updated) != 0 {
				test.Errorf("削除を受け付けた行に状態を書かないはずが %v でした", store.updated)
			}
			if testCase.workload.TenantDeleting && len(testCase.observer.observed) != 0 {
				test.Error("Tenant が削除中なら、Kubernetes を読まないはずです")
			}
		})
	}
}

// TestWorkloadStep_RunFailures は、1つの失敗で他を止めないことと、一覧が読めなければ何もしないことを確かめる。
func TestWorkloadStep_RunFailures(test *testing.T) {
	test.Run("1つの Workload が失敗しても、他を続け、失敗を返す", func(test *testing.T) {
		store := &fakeWorkloadStore{workloads: []model.Workload{{ID: "a", Count: 2}, {ID: "b", Count: 2}}}
		observer := &fakeWorkloadObserver{failOn: "a", observations: map[sharedmodel.WorkloadID]model.WorkloadObservation{"b": runningObservation()}}
		err := NewWorkloadStep(store, observer, fixedNow()).Run(test.Context())
		if err == nil || !slices.Equal(observer.observed, []sharedmodel.WorkloadID{"a", "b", "b"}) || len(store.updated) != 1 {
			test.Errorf("両方を読み、b だけ読み直して書いて、失敗を返すはずが %v、%v、%v でした", observer.observed, store.updated, err)
		}
	})
	test.Run("一覧が読めなければ、何もせずに失敗する", func(test *testing.T) {
		observer := &fakeWorkloadObserver{}
		if err := NewWorkloadStep(&fakeWorkloadStore{err: errors.New("DB が落ちました")}, observer, fixedNow()).Run(test.Context()); err == nil || len(observer.observed) != 0 {
			test.Errorf("失敗して何も読まないはずが %v、%v でした", observer.observed, err)
		}
	})
	test.Run("名前は workload", func(test *testing.T) {
		if NewWorkloadStep(nil, nil, nil).Name() != "workload" {
			test.Error("Name は workload のはずです")
		}
	})
}

// TestWorkloadStep_RunFailedPods は、足りていない間だけ追い出された Instance を読んで判断し直すことと、読めなければ書かずに失敗することを確かめる。
func TestWorkloadStep_RunFailedPods(test *testing.T) {
	now := fixedNow()()
	settled, generation, ready := int64(1), int64(1), 1
	since := now.Add(-2 * time.Minute)
	status := model.WorkloadRunning
	short := model.Workload{
		ID: "a", Count: 2, SpecVersion: 1, Generation: 1, TenantReady: true, SettledGeneration: &settled, ObservedGeneration: &generation,
		Status: &status, ReadyCount: &ready, UnreadySince: &since, ObservedSpecVersion: &ready,
	}
	observation := runningObservation()
	observation.ReadyInstanceCount, observation.AvailableInstances, observation.InstanceCount = 1, 1, 1
	observation.Instances = []model.InstanceObservation{{SpecVersion: 1, Ready: true, ReadySince: now.Add(-time.Hour)}}
	evicted := model.InstanceObservation{SpecVersion: 1, Problems: []model.InstanceProblem{{Code: "evicted", At: now.Add(-30 * time.Second)}}}
	test.Run("足りていなければ追い出された Pod を読み、理由に入れる", func(test *testing.T) {
		store := &fakeWorkloadStore{workloads: []model.Workload{short}}
		observer := &fakeWorkloadObserver{observations: map[sharedmodel.WorkloadID]model.WorkloadObservation{"a": observation}, failedPods: []model.InstanceObservation{evicted}}
		if err := NewWorkloadStep(store, observer, fixedNow()).Run(test.Context()); err != nil {
			test.Fatal(err)
		}
		state := store.updated["a"]
		if state.Status != model.WorkloadDegraded || len(state.Reasons) != 2 || state.Reasons[0].Code != "evicted" || state.Reasons[1].Code != "instances_unavailable" {
			test.Errorf("degraded で evicted と instances_unavailable のはずが %+v でした", state)
		}
	})
	test.Run("足りていなければ、読めなかったときに書かずに失敗する", func(test *testing.T) {
		store := &fakeWorkloadStore{workloads: []model.Workload{short}}
		observer := &fakeWorkloadObserver{observations: map[sharedmodel.WorkloadID]model.WorkloadObservation{"a": observation}, failedErr: errors.New("読めません")}
		if err := NewWorkloadStep(store, observer, fixedNow()).Run(test.Context()); err == nil || len(store.updated) != 0 {
			test.Errorf("失敗して書かないはずが %v、%v でした", err, store.updated)
		}
	})
	test.Run("足りていなければ、追い出された Pod は読まない", func(test *testing.T) {
		store := &fakeWorkloadStore{workloads: []model.Workload{{ID: "a", Count: 2, SpecVersion: 1, Generation: 1}}}
		observer := &fakeWorkloadObserver{observations: map[sharedmodel.WorkloadID]model.WorkloadObservation{"a": runningObservation()}}
		if err := NewWorkloadStep(store, observer, fixedNow()).Run(test.Context()); err != nil || observer.failedReads != 0 {
			test.Errorf("読まないはずが %d 回、%v でした", observer.failedReads, err)
		}
	})
}

// TestWorkloadStep_Event は、状態を書くときに、履歴の1件も一緒に渡すことを確かめる。
func TestWorkloadStep_Event(test *testing.T) {
	id := sharedmodel.WorkloadID("w-1")
	store := &fakeWorkloadStore{workloads: []model.Workload{{ID: id, TenantReady: true, Generation: 1, Count: 1, SpecVersion: 1}}}
	observer := &fakeWorkloadObserver{observations: map[sharedmodel.WorkloadID]model.WorkloadObservation{id: {}}}
	if err := NewWorkloadStep(store, observer, fixedNow()).Run(test.Context()); err != nil {
		test.Fatal(err)
	}
	if len(store.events) != 1 || store.events[0] == nil || store.events[0].Status != model.WorkloadProgressing || !store.events[0].At.Equal(fixedNow()()) {
		test.Errorf("progressing の履歴が 1 件のはずが %+v でした", store.events)
	}
}
