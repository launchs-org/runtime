// Package service は、Route の操作の手順を組み立てる。
package service

import (
	"context"
	"fmt"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/route/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// RouteStore は、service が必要とする Route の保存の操作(repository が満たす)。
type RouteStore interface {
	// Create は、向け先の Workload をロックして受けられるかを確かめ、保存する。
	Create(ctx context.Context, route model.Route) error
	// Get は Route を読む。無ければ model.ErrRouteNotFound。
	Get(ctx context.Context, id sharedmodel.RouteID) (model.Route, error)
	// List は、条件に合う Route を作った順に返す。
	List(ctx context.Context, query model.RouteQuery) ([]model.Route, error)
	// Update は、Route をロックして読み、change を適用し、向け先が変わっていれば確かめて保存する。
	Update(ctx context.Context, id sharedmodel.RouteID, change func(route *model.Route) error) (model.Route, error)
}

// RouteService は Route の作成、取得、一覧、付け替え、削除の手順を組み立てる。
type RouteService struct {
	store RouteStore
	newID func() (sharedmodel.RouteID, error)
	now   func() time.Time
}

// NewRouteService は RouteService を作る。
func NewRouteService(store RouteStore, newID func() (sharedmodel.RouteID, error), now func() time.Time) *RouteService {
	return &RouteService{store: store, newID: newID, now: now}
}

// Create は、Tenant の中に Route を作る。クラスタへの反映は reconciler が後で行う。
func (svc *RouteService) Create(ctx context.Context, tenantID sharedmodel.TenantID, input model.RouteInput) (model.Route, error) {
	id, err := svc.newID()
	if err != nil {
		return model.Route{}, fmt.Errorf("Route の ID の発行: %w", err)
	}
	route, err := model.NewRoute(id, tenantID, input, svc.now())
	if err != nil {
		return model.Route{}, err
	}
	if err := svc.store.Create(ctx, route); err != nil {
		return model.Route{}, fmt.Errorf("Route の保存: %w", err)
	}
	return route, nil
}

// Get は Route を返す。
func (svc *RouteService) Get(ctx context.Context, id sharedmodel.RouteID) (model.Route, error) {
	route, err := svc.store.Get(ctx, id)
	if err != nil {
		return model.Route{}, fmt.Errorf("Route の取得: %w", err)
	}
	return route, nil
}

// List は、query の条件に合う Route を1ページ分返す。1件多く読んで、続きがあるかを知る。
func (svc *RouteService) List(ctx context.Context, query model.RouteQuery, cursor string) (model.RoutePage, error) {
	limit := query.Limit
	if limit < 1 {
		return model.RoutePage{}, rule.NewInputError("limit", "1 以上にしてください")
	}
	if cursor != "" {
		decoded, err := model.DecodeRouteCursor(cursor)
		if err != nil {
			return model.RoutePage{}, err
		}
		query.After = &decoded
	}
	query.Limit = limit + 1
	routes, err := svc.store.List(ctx, query)
	if err != nil {
		return model.RoutePage{}, fmt.Errorf("Route の一覧の取得: %w", err)
	}
	page := model.RoutePage{Items: routes}
	if len(routes) > limit {
		page.Items = routes[:limit]
		page.NextCursor = page.Items[limit-1].Cursor().Encode()
	}
	return page, nil
}

// Retarget は向け先を付け替える。
func (svc *RouteService) Retarget(ctx context.Context, id sharedmodel.RouteID, change model.RouteChange) (model.Route, error) {
	route, err := svc.store.Update(ctx, id, func(route *model.Route) error {
		return route.Retarget(change, svc.now())
	})
	if err != nil {
		return model.Route{}, fmt.Errorf("Route の付け替え: %w", err)
	}
	return route, nil
}

// Delete は Route の削除を受け付ける。削除中にもう一度呼んでも成功する。
func (svc *RouteService) Delete(ctx context.Context, id sharedmodel.RouteID) (model.Route, error) {
	route, err := svc.store.Update(ctx, id, func(route *model.Route) error {
		route.RequestDelete(svc.now())
		return nil
	})
	if err != nil {
		return model.Route{}, fmt.Errorf("Route の削除の受け付け: %w", err)
	}
	return route, nil
}
