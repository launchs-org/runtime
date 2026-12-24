// Package service は、Tenant を Kubernetes に反映する手順を持つ。
package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/launchs-org/reconciler/base/rule"

	"github.com/launchs-org/reconciler/tenant/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TenantSource は、反映するべき Tenant を読む(repository が満たす)。
type TenantSource interface {
	// List は、DB にあるすべての Tenant(削除を受け付けたものを含む)を返す。
	List(ctx context.Context) ([]model.Tenant, error)
}

// TenantCluster は、Tenant を Kubernetes に反映する操作(cluster が満たす)。
type TenantCluster interface {
	// Apply は namespace、NetworkPolicy、ResourceQuota を、tenant の姿になるよう作る(違えば置き換える)。
	Apply(ctx context.Context, tenant model.Tenant, rules rule.NetworkRules) error
	// Delete は Tenant の namespace を消す。すでに無ければ何もしない。
	Delete(ctx context.Context, tenant model.Tenant) error
}

// TenantStep は、Tenant を反映する仕事(shared/service の Step)。
type TenantStep struct {
	source  TenantSource
	cluster TenantCluster
	rules   rule.NetworkRules
	results *rule.TenantResults
}

// NewTenantStep は TenantStep を作る。results には、失敗した Tenant を書く(WorkloadStep と同じものを渡す)。
func NewTenantStep(source TenantSource, cluster TenantCluster, rules rule.NetworkRules, results *rule.TenantResults) *TenantStep {
	return &TenantStep{source: source, cluster: cluster, rules: rules, results: results}
}

// Name はログと区間に出す、仕事の名前。
func (step *TenantStep) Name() string {
	return "tenant"
}

// Run は、DB のすべての Tenant を Kubernetes に反映する。
// 1つの Tenant の失敗で、他の Tenant の反映を止めない。失敗は集めて返し、次の回でやり直す。
func (step *TenantStep) Run(ctx context.Context) error {
	step.results.Reset()
	tenants, err := step.source.List(ctx)
	if err != nil {
		step.results.FailAll()
		return fmt.Errorf("Tenant の一覧の読み込み: %w", err)
	}
	var failures []error
	for _, tenant := range tenants {
		if err := sharedmodel.CachedFirst(ctx, func(ctx context.Context) error { return step.reconcile(ctx, tenant) }); err != nil {
			step.results.Fail(tenant.ID)
			failures = append(failures, fmt.Errorf("Tenant %s の反映: %w", tenant.ID, err))
		}
	}
	return errors.Join(failures...)
}

// reconcile は1つの Tenant を反映する。削除を受け付けていれば消し、そうでなければ作る(違えば置き換える)。
func (step *TenantStep) reconcile(ctx context.Context, tenant model.Tenant) error {
	if tenant.DeleteRequested {
		return step.cluster.Delete(ctx, tenant)
	}
	return step.cluster.Apply(ctx, tenant, step.rules)
}
