package service

import (
	"context"
	"errors"
	"testing"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

// fakeWorkloadStore は、決めた Workload を返し、書いたものを記録する WorkloadStore の偽物。
type fakeWorkloadStore struct {
	workloads []model.Workload
	err       error
	updated   map[sharedmodel.WorkloadID]model.WorkloadState
	deleted   []sharedmodel.WorkloadID
}

// List は、決めた Workload かエラーを返す。
func (fake *fakeWorkloadStore) List(context.Context) ([]model.Workload, error) {
	return fake.workloads, fake.err
}

// UpdateState は、書いた状態を記録する。
func (fake *fakeWorkloadStore) UpdateState(_ context.Context, id sharedmodel.WorkloadID, state model.WorkloadState) error {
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
}

// ObserveWorkload は、決めた様子を返し、読んだ Workload を記録する。
func (fake *fakeWorkloadObserver) ObserveWorkload(_ context.Context, workload model.Workload) (model.WorkloadObservation, error) {
	fake.observed = append(fake.observed, workload.ID)
	if workload.ID == fake.failOn {
		return model.WorkloadObservation{}, errors.New("Kubernetes に届きません")
	}
	return fake.observations[workload.ID], nil
}

// runningObservation は、2台が今の版で使える様子。
func runningObservation() model.WorkloadObservation {
	return model.WorkloadObservation{
		DeploymentFound: true, Generation: 1, ObservedGeneration: 1, SpecReplicas: 2, TemplateSpecVersion: 1,
		Replicas: 2, UpdatedReplicas: 2, AvailableReplicas: 2, InstanceCount: 2, ReadyInstanceCount: 2,
	}
}

// TestWorkloadStep_RunWritesJudgedState は、判断した状態を、行を読んだときの generation つきで書くことと、同じなら書かないことを確かめる。
func TestWorkloadStep_RunWritesJudgedState(test *testing.T) {
	store := &fakeWorkloadStore{workloads: []model.Workload{{ID: "a", Count: 2, SpecVersion: 1, Generation: 5}}}
	observer := &fakeWorkloadObserver{observations: map[sharedmodel.WorkloadID]model.WorkloadObservation{"a": runningObservation()}}
	step := NewWorkloadStep(store, observer)
	if err := step.Run(test.Context()); err != nil {
		test.Fatal(err)
	}
	state, written := store.updated["a"]
	if !written || state.Status != model.WorkloadRunning || state.ReadyCount != 2 || state.ObservedGeneration != 5 ||
		state.ObservedSpecVersion == nil || *state.ObservedSpecVersion != 1 {
		test.Fatalf("running、ready 2、反映済みの版 1、generation 5 を書くはずが %+v でした", state)
	}

	// DB が同じ状態になった後は、書かない
	status, generation, ready, version := model.WorkloadRunning, int64(5), 2, 1
	store = &fakeWorkloadStore{workloads: []model.Workload{{
		ID: "a", Count: 2, SpecVersion: 1, Generation: 5,
		Status: &status, ReasonsEmpty: true, ReadyCount: &ready, ObservedGeneration: &generation, ObservedSpecVersion: &version,
	}}}
	if err := NewWorkloadStep(store, observer).Run(test.Context()); err != nil || len(store.updated) != 0 {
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
		{"Deployment が残っていれば行を残す", &fakeWorkloadObserver{observations: map[sharedmodel.WorkloadID]model.WorkloadObservation{"a": {DeploymentFound: true}}},
			model.Workload{ID: "a", DeleteRequested: true}, false, false},
		{"Deployment が無くても、動いている Pod が残っていれば行を残す", &fakeWorkloadObserver{observations: map[sharedmodel.WorkloadID]model.WorkloadObservation{"a": {InstanceCount: 1}}},
			model.Workload{ID: "a", DeleteRequested: true}, false, false},
		{"読めなければ行を残し、失敗を返す", &fakeWorkloadObserver{failOn: "a"}, model.Workload{ID: "a", DeleteRequested: true}, false, true},
		{"Tenant が削除中なら、読みもせず、消しもしない", &fakeWorkloadObserver{}, model.Workload{ID: "a", DeleteRequested: true, TenantDeleting: true}, false, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			store := &fakeWorkloadStore{workloads: []model.Workload{testCase.workload}}
			err := NewWorkloadStep(store, testCase.observer).Run(test.Context())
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
		err := NewWorkloadStep(store, observer).Run(test.Context())
		if err == nil || len(observer.observed) != 2 || len(store.updated) != 1 {
			test.Errorf("両方を読み、b だけ書いて、失敗を返すはずが %v、%v、%v でした", observer.observed, store.updated, err)
		}
	})
	test.Run("一覧が読めなければ、何もせずに失敗する", func(test *testing.T) {
		observer := &fakeWorkloadObserver{}
		if err := NewWorkloadStep(&fakeWorkloadStore{err: errors.New("DB が落ちました")}, observer).Run(test.Context()); err == nil || len(observer.observed) != 0 {
			test.Errorf("失敗して何も読まないはずが %v、%v でした", observer.observed, err)
		}
	})
	test.Run("名前は workload", func(test *testing.T) {
		if NewWorkloadStep(nil, nil).Name() != "workload" {
			test.Error("Name は workload のはずです")
		}
	})
}
