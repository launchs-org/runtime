// Package service は watcher の手順(Kubernetes の様子を DB に書き戻す仕事)を持つ。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

// TenantStore は、Tenant の読み書き(repository が満たす)。watcher が書くのは状態の列と、消え終わった行の削除だけ。
type TenantStore interface {
	// List は、DB にあるすべての Tenant を返す。only があれば、その ID のものだけ。
	List(ctx context.Context, only ...sharedmodel.TenantID) ([]model.Tenant, error)
	// UpdateStatus は、状態と理由を書く。
	UpdateStatus(ctx context.Context, id sharedmodel.TenantID, state model.TenantState) error
	// Delete は、消え終わった Tenant の行を消す。
	Delete(ctx context.Context, id sharedmodel.TenantID) error
}

// TenantObserver は、Kubernetes にある Tenant のものの様子を読む(cluster が満たす。読むだけ)。
type TenantObserver interface {
	Observe(ctx context.Context, tenant model.Tenant) (model.TenantObservation, error)
}

// TenantStep は、Tenant の状態を DB に書き戻す仕事(shared/service の Step)。
type TenantStep struct {
	store    TenantStore
	observer TenantObserver
}

// NewTenantStep は TenantStep を作る。
func NewTenantStep(store TenantStore, observer TenantObserver) *TenantStep {
	return &TenantStep{store: store, observer: observer}
}

// Name はログと区間に出す、仕事の名前。
func (step *TenantStep) Name() string {
	return "tenant"
}

// Run は、すべての Tenant の状態を確かめて書き戻す。
// 1つの Tenant の失敗で、他の Tenant を止めない。失敗は集めて返し、次の回でやり直す。
func (step *TenantStep) Run(ctx context.Context) error {
	return step.observeAll(ctx)
}

// RunFor は、変わった1つだけを確かめて書き戻す。
func (step *TenantStep) RunFor(ctx context.Context, change sharedmodel.Change) error {
	if change.Kind != sharedmodel.ChangeTenant {
		return nil
	}
	return step.observeAll(ctx, sharedmodel.TenantID(change.ID))
}

// observeAll は、only のもの(無ければ全部)を1つずつ確かめる。
func (step *TenantStep) observeAll(ctx context.Context, only ...sharedmodel.TenantID) error {
	tenants, err := step.store.List(ctx, only...)
	if err != nil {
		return fmt.Errorf("Tenant の一覧の読み込み: %w", err)
	}
	var failures []error
	for _, tenant := range tenants {
		if err := sharedmodel.CachedFirst(ctx, func(ctx context.Context) error { return step.observe(ctx, tenant) }); err != nil {
			failures = append(failures, fmt.Errorf("Tenant %s の確認: %w", tenant.ID, err))
		}
	}
	return errors.Join(failures...)
}

// observe は1つの Tenant の様子を見て、必要なら DB に書く。
//
//   - 削除を受け付けていて、namespace が消え終わっていれば、行を消す(消え終わったことを確かめて行を消すのは watcher の仕事)
//   - 削除を受け付けていて、まだ残っていれば、何もしない(状態は deleting と決まっているので、書く必要が無い)
//   - それ以外は、状態を判断して、DB と違うときだけ書く
func (step *TenantStep) observe(ctx context.Context, tenant model.Tenant) error {
	observation, err := step.observer.Observe(ctx, tenant)
	if err != nil {
		return err
	}
	if tenant.DeleteRequested {
		if observation.NamespaceExists {
			return nil
		}
		if err := sharedmodel.RequireLive(ctx); err != nil {
			return err
		}
		slog.InfoContext(ctx, "消え終わった Tenant の行を削除します", "tenant_id", tenant.ID.String())
		return step.store.Delete(ctx, tenant.ID)
	}
	state := observation.Judge()
	if tenant.Matches(state) {
		return nil
	}
	if err := sharedmodel.RequireLive(ctx); err != nil {
		return err
	}
	slog.InfoContext(ctx, "Tenant の状態を更新します", "tenant_id", tenant.ID.String(), "status", state.Status)
	return step.store.UpdateStatus(ctx, tenant.ID, state)
}
