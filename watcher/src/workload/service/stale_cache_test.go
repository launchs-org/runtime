package service

import (
	"context"
	"testing"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/workload/model"
)

// staleObserver は、写しと API で違う様子を返す WorkloadObserver の偽物。
type staleObserver struct {
	cached, live model.WorkloadObservation
	liveReads    int
}

func (fake *staleObserver) ObserveWorkload(ctx context.Context, _ model.Workload) (model.WorkloadObservation, error) {
	if sharedmodel.ReadsCache(ctx) {
		return fake.cached, nil
	}
	fake.liveReads++
	return fake.live, nil
}

func (fake *staleObserver) ObserveFailedInstances(context.Context, model.Workload) ([]model.InstanceObservation, error) {
	return nil, nil
}

// TestWorkloadStep_StaleCache は、写しが古くても、API を読み直してから書くことと、変わりが無ければ API を読まないことを確かめる。
func TestWorkloadStep_StaleCache(test *testing.T) {
	gone, present := model.WorkloadObservation{}, runningObservation()
	deleting := model.Workload{ID: "a", Count: 2, SpecVersion: 1, DeleteRequested: true}
	cases := []struct {
		name                  string
		workload              model.Workload
		observer              staleObserver
		wantDelete, wantWrite int
		wantReads             int
	}{
		{name: "写しでは消えていても、API に残っていれば、行を消さない", workload: deleting, observer: staleObserver{cached: gone, live: present}, wantReads: 1},
		{name: "API でも消えていれば、行を消す", workload: deleting, observer: staleObserver{cached: gone, live: gone}, wantDelete: 1, wantReads: 1},
		{name: "写しに残っていれば、何もせず、API も読まない", workload: deleting, observer: staleObserver{cached: present, live: gone}},
		{name: "状態が変わっていれば、API を読み直して書く", workload: model.Workload{ID: "a", Count: 2, SpecVersion: 1}, observer: staleObserver{cached: present, live: present}, wantWrite: 1, wantReads: 1},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			store := &fakeWorkloadStore{workloads: []model.Workload{testCase.workload}}
			if err := NewWorkloadStep(store, &testCase.observer, fixedNow()).Run(test.Context()); err != nil {
				test.Fatal(err)
			}
			if len(store.deleted) != testCase.wantDelete || len(store.updated) != testCase.wantWrite || testCase.observer.liveReads != testCase.wantReads {
				test.Errorf("削除 %d、更新 %d、読み直し %d のはずが %v、%v、%d でした", testCase.wantDelete, testCase.wantWrite, testCase.wantReads, store.deleted, store.updated, testCase.observer.liveReads)
			}
		})
	}
}
