package service

import (
	"context"
	"slices"
	"testing"
	"time"

	sharedservice "github.com/launchs-org/shared/service"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

// onlyStore は、どの ID だけに絞って読まれたかを記録する、すべての一覧の偽物。中身は返さない。
type onlyStore[Item any, ID ~string] struct{ calls [][]ID }

// List は、渡された ID を記録する。
func (fake *onlyStore[Item, ID]) List(_ context.Context, only ...ID) ([]Item, error) {
	fake.calls = append(fake.calls, only)
	return nil, nil
}

// ListJobs は、List と同じ。
func (fake *onlyStore[Item, ID]) ListJobs(ctx context.Context, only ...ID) ([]Item, error) {
	return fake.List(ctx, only...)
}

// workloadOnly は、Workload の書き込みを持つ onlyStore。
type workloadOnly struct {
	onlyStore[model.Workload, sharedmodel.WorkloadID]
	WorkloadStore
}

// List は、渡された ID を記録する。
func (fake *workloadOnly) List(ctx context.Context, only ...sharedmodel.WorkloadID) ([]model.Workload, error) {
	return fake.onlyStore.List(ctx, only...)
}

// routeOnly は、Route の書き込みを持つ onlyStore。
type routeOnly struct {
	onlyStore[model.Route, sharedmodel.RouteID]
	RouteStore
}

// List は、渡された ID を記録する。
func (fake *routeOnly) List(ctx context.Context, only ...sharedmodel.RouteID) ([]model.Route, error) {
	return fake.onlyStore.List(ctx, only...)
}

// TestStep_RunFor は、変わった1つだけを読み、関係の無い種類では何も読まないことを確かめる。
func TestStep_RunFor(test *testing.T) {
	workloads, routes := &workloadOnly{}, &routeOnly{}
	steps := []sharedservice.ChangeStep{
		NewWorkloadStep(workloads, nil, time.Now), NewRouteStep(routes, nil),
		NewTenantStep(nil, nil), NewVolumeStep(nil, nil), // 読めば落ちる
	}
	for _, change := range []sharedmodel.Change{{Kind: sharedmodel.ChangeWorkload, ID: "w-1"}, {Kind: sharedmodel.ChangeRoute, ID: "r-1"}} {
		for _, step := range steps {
			if err := step.RunFor(test.Context(), change); err != nil {
				test.Fatal(err)
			}
		}
	}
	if len(workloads.calls) != 1 || !slices.Equal(workloads.calls[0], []sharedmodel.WorkloadID{"w-1"}) {
		test.Errorf("w-1 だけを 1 回読むはずが %v でした", workloads.calls)
	}
	if len(routes.calls) != 1 || !slices.Equal(routes.calls[0], []sharedmodel.RouteID{"r-1"}) {
		test.Errorf("r-1 だけを 1 回読むはずが %v でした", routes.calls)
	}
}

// TestExitQueue_Pending は、足すと知らせが届き、同じ終了を1つにまとめ、書けたものだけが除かれることを確かめる。
func TestExitQueue_Pending(test *testing.T) {
	changes := sharedservice.NewQueue()
	changes.Open()
	queue := NewExitQueue(changes)
	for _, instance := range []string{"one", "two", "one"} {
		queue.Add(model.InstanceExit{WorkloadID: "w-1", Instance: instance})
	}
	if change, ok := changes.Take(); !ok || change != (sharedmodel.Change{Kind: sharedmodel.ChangeWorkload, ID: "w-1"}) {
		test.Errorf("w-1 の知らせが届くはずが %v でした", change)
	}
	if exits := queue.Pending(1); len(exits) != 1 {
		test.Errorf("1 件までのはずが %d 件でした", len(exits))
	}
	store := &fakeHistoryStore{failOn: "one"}
	if err := NewInstanceExitStep(store, queue).RunFor(test.Context(), sharedmodel.Change{}); err == nil {
		test.Error("書けなかった失敗を返すはずです")
	}
	if left := queue.Pending(10); len(left) != 1 || left[0].Instance != "one" {
		test.Errorf("書けなかった one だけが残るはずが %+v でした", left)
	}
}
