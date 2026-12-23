package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/route/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeRoutes は、メモリの中の RouteStore。
type fakeRoutes struct {
	routes []model.Route
	query  model.RouteQuery
	err    error
}

// Create は足す。
func (fake *fakeRoutes) Create(_ context.Context, route model.Route) error {
	fake.routes = append(fake.routes, route)
	return fake.err
}

// Get は先頭を返す。
func (fake *fakeRoutes) Get(context.Context, sharedmodel.RouteID) (model.Route, error) {
	if fake.err != nil {
		return model.Route{}, fake.err
	}
	return fake.routes[0], nil
}

// List は、条件を覚えて Limit 件まで返す。
func (fake *fakeRoutes) List(_ context.Context, query model.RouteQuery) ([]model.Route, error) {
	fake.query = query
	return fake.routes[:min(query.Limit, len(fake.routes))], fake.err
}

// Update は先頭に change を適用する。
func (fake *fakeRoutes) Update(_ context.Context, _ sharedmodel.RouteID, change func(route *model.Route) error) (model.Route, error) {
	if fake.err != nil {
		return model.Route{}, fake.err
	}
	route := fake.routes[0]
	if err := change(&route); err != nil {
		return model.Route{}, err
	}
	fake.routes[0] = route
	return route, nil
}

// routeInput は、path だけを変えた、正しい作成の要求。
func routeInput(path string) model.RouteInput {
	return model.RouteInput{Host: "a.example.com", Path: path, WorkloadID: "01997a3e-0000-7000-8000-000000000001", Port: "web"}
}

// TestRouteService_Operations は、作成、取得、一覧の区切り、付け替え、削除を確かめる。
func TestRouteService_Operations(test *testing.T) {
	fake := &fakeRoutes{}
	svc := NewRouteService(fake, model.NewRouteID, func() time.Time { return time.Unix(10, 0) })
	for _, path := range []string{"/", "/api"} {
		if _, err := svc.Create(test.Context(), "t-1", routeInput(path)); err != nil {
			test.Fatal(err)
		}
	}
	page, err := svc.List(test.Context(), model.RouteQuery{TenantID: "t-1", WorkloadID: "w-1", Limit: 1}, "")
	if err != nil || len(page.Items) != 1 || page.NextCursor == "" || fake.query.WorkloadID != "w-1" {
		test.Fatalf("1件で続きありのはずが %+v、%v でした", page, err)
	}
	page, err = svc.List(test.Context(), model.RouteQuery{TenantID: "t-1", Limit: 5}, page.NextCursor)
	if err != nil || page.NextCursor != "" || fake.query.After == nil {
		test.Fatalf("続き無しのはずが %+v、%v でした", page, err)
	}
	port := "admin"
	if route, err := svc.Retarget(test.Context(), "r", model.RouteChange{Port: &port}); err != nil || route.Record().Port != "admin" {
		test.Fatalf("admin に変わるはずが %v でした", err)
	}
	if route, err := svc.Delete(test.Context(), "r"); err != nil || route.Status() != model.RouteDeleting {
		test.Fatalf("deleting のはずが %v でした", err)
	}
	if _, err := svc.Get(test.Context(), "r"); err != nil {
		test.Fatal(err)
	}
}

// TestRouteService_Errors は、入力の誤りと、保存の失敗がそのまま返ることを確かめる。
func TestRouteService_Errors(test *testing.T) {
	failure, port := errors.New("DB の失敗"), "web"
	svc := NewRouteService(&fakeRoutes{err: failure}, model.NewRouteID, time.Now)
	list := func(limit int, cursor string) error {
		_, err := svc.List(test.Context(), model.RouteQuery{TenantID: "t", Limit: limit}, cursor)
		return err
	}
	create := func(input model.RouteInput) error { _, err := svc.Create(test.Context(), "t", input); return err }
	checks := map[string]func() error{
		"作成":   func() error { return create(routeInput("/")) },
		"取得":   func() error { _, err := svc.Get(test.Context(), "r"); return err },
		"一覧":   func() error { return list(1, "") },
		"付け替え": func() error { _, err := svc.Retarget(test.Context(), "r", model.RouteChange{Port: &port}); return err },
		"削除":   func() error { _, err := svc.Delete(test.Context(), "r"); return err },
	}
	for name, check := range checks {
		if err := check(); !errors.Is(err, failure) {
			test.Errorf("%s は DB の失敗のはずが %v でした", name, err)
		}
	}
	for name, err := range map[string]error{"limit": list(0, ""), "cursor": list(1, "x"), "入力": create(model.RouteInput{})} {
		if err == nil || errors.Is(err, failure) {
			test.Errorf("%s の誤りは、保存の前に断るはずが %v でした", name, err)
		}
	}
}
