// Package crosstest は、2つ以上の機能にまたがる動きを確かめる。使うのは、それぞれの機能の公開された入り口だけ。
package crosstest

import (
	"context"
	"slices"
	"testing"
	"time"

	sharedservice "github.com/launchs-org/shared/service"

	sharedmodel "github.com/launchs-org/shared/model"
	routemodel "github.com/launchs-org/watcher/route/model"
	routeservice "github.com/launchs-org/watcher/route/service"
	tenantservice "github.com/launchs-org/watcher/tenant/service"
	volumeservice "github.com/launchs-org/watcher/volume/service"
	workloadmodel "github.com/launchs-org/watcher/workload/model"
	workloadservice "github.com/launchs-org/watcher/workload/service"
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
	onlyStore[workloadmodel.Workload, sharedmodel.WorkloadID]
	workloadservice.WorkloadStore
}

// List は、渡された ID を記録する。
func (fake *workloadOnly) List(ctx context.Context, only ...sharedmodel.WorkloadID) ([]workloadmodel.Workload, error) {
	return fake.onlyStore.List(ctx, only...)
}

// routeOnly は、Route の書き込みを持つ onlyStore。
type routeOnly struct {
	onlyStore[routemodel.Route, sharedmodel.RouteID]
	routeservice.RouteStore
}

// List は、渡された ID を記録する。
func (fake *routeOnly) List(ctx context.Context, only ...sharedmodel.RouteID) ([]routemodel.Route, error) {
	return fake.onlyStore.List(ctx, only...)
}

// TestStep_RunFor は、変わった1つだけを読み、関係の無い種類では何も読まないことを確かめる。
func TestStep_RunFor(test *testing.T) {
	workloads, routes := &workloadOnly{}, &routeOnly{}
	steps := []sharedservice.ChangeStep{
		workloadservice.NewWorkloadStep(workloads, nil, time.Now), routeservice.NewRouteStep(routes, nil),
		tenantservice.NewTenantStep(nil, nil), volumeservice.NewVolumeStep(nil, nil), // 読めば落ちる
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
