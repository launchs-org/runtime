package service

import (
	"context"
	"errors"
	"testing"

	"github.com/launchs-org/reconciler/base/rule"

	"github.com/launchs-org/reconciler/route/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeRouteStepParts は、RouteSource と RouteCluster の偽物。
type fakeRouteStepParts struct {
	routes  []model.Route
	applied []sharedmodel.RouteID
	deleted []sharedmodel.RouteID
	err     error
}

// List は決めた一覧を返す。
func (fake *fakeRouteStepParts) List(context.Context) ([]model.Route, error) {
	return fake.routes, nil
}

// Wanted は続けてよいと答える。
func (fake *fakeRouteStepParts) Wanted(context.Context, sharedmodel.RouteID) (bool, error) {
	return true, nil
}

// ApplyRoute は記録する。
func (fake *fakeRouteStepParts) ApplyRoute(ctx context.Context, route model.Route, stillWanted rule.CreateGuard) error {
	fake.applied = append(fake.applied, route.ID)
	if _, err := stillWanted(ctx); err != nil {
		return err
	}
	return fake.err
}

// DeleteRoute は記録する。
func (fake *fakeRouteStepParts) DeleteRoute(_ context.Context, route model.Route) error {
	fake.deleted = append(fake.deleted, route.ID)
	return nil
}

// TestRouteStep_Run は、状態ごとの呼び分けと、1つの失敗で他を止めないことを確かめる。
func TestRouteStep_Run(test *testing.T) {
	fake := &fakeRouteStepParts{err: errors.New("失敗"), routes: []model.Route{
		{ID: "a", TenantReady: true}, {ID: "waiting"}, {ID: "gone", DeleteRequested: true},
		{ID: "tenant", TenantDeleting: true, DeleteRequested: true}, {ID: "b", TenantReady: true},
	}}
	step := NewRouteStep(fake, fake, rule.NewTenantResults())
	if err := step.Run(test.Context()); !errors.Is(err, fake.err) {
		test.Errorf("失敗が返るはずが %v でした", err)
	}
	if len(fake.applied) != 2 || len(fake.deleted) != 1 || fake.deleted[0] != "gone" || step.Name() != "route" {
		test.Errorf("a と b を反映し、gone を消すはずが %v、%v でした", fake.applied, fake.deleted)
	}
}
