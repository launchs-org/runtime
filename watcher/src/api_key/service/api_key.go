// Package service は、Workload の鍵 の様子を DB に書き戻す手順を持つ。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/api_key/model"
)

// APIKeyStore は、Workload の鍵を読み、使えなくする(repository が満たす)。
type APIKeyStore interface {
	// ListStale は、反映が終わった Workload の、今の版ではない版の、使えるままの鍵を返す。
	ListStale(ctx context.Context) ([]model.StaleKey, error)
	// Revoke は、鍵を使えなくする。その間に今の版に戻っていれば、何もせず false を返す。
	Revoke(ctx context.Context, key model.StaleKey, now time.Time) (bool, error)
}

// VersionObserver は、ある版の Instance が残っているかを読む(cluster が満たす)。
type VersionObserver interface {
	VersionRunning(ctx context.Context, key model.StaleKey) (bool, error)
}

// APIKeyStep は、もう動いていない版の鍵を使えなくする仕事(shared/service の Step)。
// 漏れた古い鍵が、使われ続けないようにするため。
type APIKeyStep struct {
	store    APIKeyStore
	observer VersionObserver
	now      func() time.Time
}

// NewAPIKeyStep は APIKeyStep を作る。
func NewAPIKeyStep(store APIKeyStore, observer VersionObserver, now func() time.Time) *APIKeyStep {
	return &APIKeyStep{store: store, observer: observer, now: now}
}

// Name はログと区間に出す、仕事の名前。
func (step *APIKeyStep) Name() string {
	return "api_key"
}

// Run は、古い版の鍵を1つずつ確かめる。1つの失敗で、他を止めない。
func (step *APIKeyStep) Run(ctx context.Context) error {
	keys, err := step.store.ListStale(ctx)
	if err != nil {
		return fmt.Errorf("Workload の鍵の一覧の読み込み: %w", err)
	}
	var failures []error
	for _, key := range keys {
		if err := sharedmodel.CachedFirst(ctx, func(ctx context.Context) error { return step.revoke(ctx, key) }); err != nil {
			failures = append(failures, fmt.Errorf("Workload %s の鍵 %s の確認: %w", key.WorkloadID, key.ID, err))
		}
	}
	return errors.Join(failures...)
}

// revoke は、その版の Instance が残っていなければ、鍵を使えなくする。読めなければ残す。
func (step *APIKeyStep) revoke(ctx context.Context, key model.StaleKey) error {
	running, err := step.observer.VersionRunning(ctx, key)
	if err != nil || running {
		return err
	}
	if err := sharedmodel.RequireLive(ctx); err != nil {
		return err
	}
	revoked, err := step.store.Revoke(ctx, key, step.now())
	if err != nil {
		return err
	}
	if revoked {
		slog.InfoContext(ctx, "古い版の Workload の鍵を使えなくしました", "workload_id", key.WorkloadID.String(), "spec_version", key.SpecVersion, "key_id", key.ID)
	}
	return nil
}
