package service

import (
	"context"
	"errors"
	"testing"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/route/model"
)

// fakeRouteStore は、RouteStore と RouteObserver の偽物。
type fakeRouteStore struct {
	routes  []model.Route
	found   map[sharedmodel.RouteID]bool
	updated []sharedmodel.RouteID
	deleted []sharedmodel.RouteID
	err     error
}

// List は決めた一覧を返す。
func (fake *fakeRouteStore) List(context.Context, ...sharedmodel.RouteID) ([]model.Route, error) {
	return fake.routes, nil
}

// UpdateState は記録する。
func (fake *fakeRouteStore) UpdateState(_ context.Context, id sharedmodel.RouteID, _ model.RouteState) error {
	fake.updated = append(fake.updated, id)
	return nil
}

// Delete は記録する。
func (fake *fakeRouteStore) Delete(_ context.Context, id sharedmodel.RouteID) error {
	fake.deleted = append(fake.deleted, id)
	return nil
}

// ObserveRoute は決めた様子を返す。broken は失敗する。
func (fake *fakeRouteStore) ObserveRoute(_ context.Context, route model.Route) (model.IngressObservation, error) {
	if route.ID == "broken" {
		return model.IngressObservation{}, fake.err
	}
	return model.IngressObservation{Found: fake.found[route.ID]}, nil
}

// TestRouteStep_Run は、記録と、Ingress が無くなってから行を消すこと、読めなければ残すことを確かめる。
func TestRouteStep_Run(test *testing.T) {
	fake := &fakeRouteStore{
		err: errors.New("読めません"),
		routes: []model.Route{
			{ID: "new"}, {ID: "no-ingress"}, {ID: "gone", DeleteRequested: true}, {ID: "left", DeleteRequested: true},
			{ID: "broken", DeleteRequested: true}, {ID: "tenant", TenantDeleting: true},
		},
		found: map[sharedmodel.RouteID]bool{"new": true, "left": true, "tenant": true},
	}
	step := NewRouteStep(fake, fake)
	if err := step.Run(test.Context()); !errors.Is(err, fake.err) {
		test.Errorf("読めない失敗が返るはずが %v でした", err)
	}
	if len(fake.updated) != 1 || fake.updated[0] != "new" || len(fake.deleted) != 1 || fake.deleted[0] != "gone" || step.Name() != "route" {
		test.Errorf("new を記録し、gone を消すはずが %v、%v でした", fake.updated, fake.deleted)
	}
}
