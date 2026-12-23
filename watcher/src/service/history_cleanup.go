package service

import (
	"context"
	"time"
)

const (
	// historyCleanupInterval は、古い履歴を消す間隔。
	historyCleanupInterval = 10 * time.Minute
	// historyKeep は、期間の中でも、Workload ごとに残す履歴の数(状態の履歴と、終わった Instance のそれぞれ)。
	historyKeep = 1000
)

// HistoryPruner は、古い履歴を消す(repository が満たす)。
type HistoryPruner interface {
	// Prune は、before より古いものと、Workload ごとに新しい方から keep 件に入らないものを消す。
	Prune(ctx context.Context, before time.Time, keep int) error
}

// HistoryCleanupStep は、古い履歴を消す仕事(shared/service の Step)。
type HistoryCleanupStep struct {
	store     HistoryPruner
	retention time.Duration
	now       func() time.Time
	next      time.Time // 次に消す時刻
}

// NewHistoryCleanupStep は HistoryCleanupStep を作る。
func NewHistoryCleanupStep(store HistoryPruner, retention time.Duration, now func() time.Time) *HistoryCleanupStep {
	return &HistoryCleanupStep{store: store, retention: retention, now: now}
}

// Name はログと区間に出す、仕事の名前。
func (step *HistoryCleanupStep) Name() string {
	return "history_cleanup"
}

// Run は、間隔が過ぎていれば、古い履歴を消す。失敗したら、次の回でやり直す。
func (step *HistoryCleanupStep) Run(ctx context.Context) error {
	now := step.now()
	if now.Before(step.next) {
		return nil
	}
	if err := step.store.Prune(ctx, now.Add(-step.retention), historyKeep); err != nil {
		return err
	}
	step.next = now.Add(historyCleanupInterval)
	return nil
}
