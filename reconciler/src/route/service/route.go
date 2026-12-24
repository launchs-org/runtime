// Package service は、Route を Kubernetes に反映する手順を持つ。
package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/launchs-org/reconciler/base/rule"

	"github.com/launchs-org/reconciler/route/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// RouteSource は、反映するべき Route を読む(repository が満たす)。
type RouteSource interface {
	List(ctx context.Context) ([]model.Route, error)
	// Wanted は、行がまだあり、削除中でないかを返す。
	Wanted(ctx context.Context, id sharedmodel.RouteID) (bool, error)
}

// RouteCluster は、Route を Kubernetes に反映する操作(cluster が満たす)。
type RouteCluster interface {
	ApplyRoute(ctx context.Context, route model.Route, stillWanted rule.CreateGuard) error
	DeleteRoute(ctx context.Context, route model.Route) error
}

// RouteStep は、Route を反映する仕事(shared/service の Step)。
// WorkloadStep の前に動かす(付け替えた後の古い向け先を消す前に、入口を変えるため)。
type RouteStep struct {
	source  RouteSource
	cluster RouteCluster
	results *rule.TenantResults
}

// NewRouteStep は RouteStep を作る。
func NewRouteStep(source RouteSource, cluster RouteCluster, results *rule.TenantResults) *RouteStep {
	return &RouteStep{source: source, cluster: cluster, results: results}
}

// Name はログと区間に出す、仕事の名前。
func (step *RouteStep) Name() string {
	return "route"
}

// Run は、すべての Route を反映する。1つの失敗で、他を止めない。
func (step *RouteStep) Run(ctx context.Context) error {
	routes, err := step.source.List(ctx)
	if err != nil {
		return fmt.Errorf("Route の一覧の読み込み: %w", err)
	}
	var failures []error
	for _, route := range routes {
		if err := sharedmodel.CachedFirst(ctx, func(ctx context.Context) error { return step.reconcile(ctx, route) }); err != nil {
			failures = append(failures, fmt.Errorf("Route %s の反映: %w", route.ID, err))
		}
	}
	return errors.Join(failures...)
}

// reconcile は1つの Route を反映する。
func (step *RouteStep) reconcile(ctx context.Context, route model.Route) error {
	switch route.Action() {
	case rule.ActionDelete:
		return step.cluster.DeleteRoute(ctx, route)
	case rule.ActionApply:
		// 同じ回に Tenant の反映が失敗していれば、外からの入口を開けない(通信の制限が古いままのことがあるため)。削除は行う
		if step.results.Failed(route.TenantID) {
			return nil
		}
		return step.cluster.ApplyRoute(ctx, route, func(ctx context.Context) (bool, error) {
			return step.source.Wanted(ctx, route.ID)
		})
	default:
		return nil
	}
}
