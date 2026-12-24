// Package service は、Route の様子を DB に書き戻す手順を持つ。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/launchs-org/watcher/base/rule"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/route/model"
)

// RouteStore は、Route の読み書き(repository が満たす)。
type RouteStore interface {
	List(ctx context.Context, only ...sharedmodel.RouteID) ([]model.Route, error)
	UpdateState(ctx context.Context, id sharedmodel.RouteID, state model.RouteState) error
	Delete(ctx context.Context, id sharedmodel.RouteID) error
}

// RouteObserver は、Kubernetes にある Route の Ingress を読む(cluster が満たす)。
type RouteObserver interface {
	ObserveRoute(ctx context.Context, route model.Route) (model.IngressObservation, error)
}

// RouteStep は、Route の状態を DB に書き戻す仕事(shared/service の Step)。
// WorkloadStep の前に動かす(Route の行が残っている間は、向け先の Workload の行を消せないため)。
type RouteStep struct {
	store    RouteStore
	observer RouteObserver
}

// NewRouteStep は RouteStep を作る。
func NewRouteStep(store RouteStore, observer RouteObserver) *RouteStep {
	return &RouteStep{store: store, observer: observer}
}

// Name はログと区間に出す、仕事の名前。
func (step *RouteStep) Name() string {
	return "route"
}

// Run は、すべての Route の状態を確かめて書き戻す。1つの失敗で、他を止めない。
func (step *RouteStep) Run(ctx context.Context) error {
	return step.observeAll(ctx)
}

// RunFor は、変わった1つだけを確かめて書き戻す。
func (step *RouteStep) RunFor(ctx context.Context, change sharedmodel.Change) error {
	if change.Kind != sharedmodel.ChangeRoute {
		return nil
	}
	return step.observeAll(ctx, sharedmodel.RouteID(change.ID))
}

// observeAll は、only のもの(無ければ全部)を1つずつ確かめる。
func (step *RouteStep) observeAll(ctx context.Context, only ...sharedmodel.RouteID) error {
	routes, err := step.store.List(ctx, only...)
	if err != nil {
		return fmt.Errorf("Route の一覧の読み込み: %w", err)
	}
	var failures []error
	for _, route := range routes {
		if err := sharedmodel.CachedFirst(ctx, func(ctx context.Context) error { return step.observe(ctx, route) }); err != nil {
			failures = append(failures, fmt.Errorf("Route %s の確認: %w", route.ID, err))
		}
	}
	return errors.Join(failures...)
}

// observe は1つの Route の様子を見て、必要なら DB に書く。削除を受け付けた行は、Ingress が無くなってから消す。
func (step *RouteStep) observe(ctx context.Context, route model.Route) error {
	action := route.Action()
	if action == rule.ActionSkip {
		return nil
	}
	observation, err := step.observer.ObserveRoute(ctx, route)
	if err != nil {
		return err
	}
	if action == rule.ActionFinishDelete {
		if observation.Found {
			return nil
		}
		if err := sharedmodel.RequireLive(ctx); err != nil {
			return err
		}
		slog.InfoContext(ctx, "消え終わった Route の行を削除します", "route_id", route.ID.String(), "tenant_id", route.TenantID.String())
		return step.store.Delete(ctx, route.ID)
	}
	state, known := observation.Judge(route)
	if !known || route.Matches(state) {
		return nil
	}
	if err := sharedmodel.RequireLive(ctx); err != nil {
		return err
	}
	slog.InfoContext(ctx, "Route の状態を更新します", "route_id", route.ID.String(), "status", state.Status)
	return step.store.UpdateState(ctx, route.ID, state)
}
