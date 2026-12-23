// Package service は、履歴の一覧の手順を組み立てる。
package service

import (
	"context"
	"fmt"

	"github.com/launchs-org/runner/history/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// HistoryStore は、履歴の読み出し(repository が満たす)。どちらも新しい順に、query.Limit より1件多く返す。
type HistoryStore interface {
	// CheckWorkload は、Workload があるかを確かめる。無ければ rule.ErrWorkloadNotFound。
	CheckWorkload(ctx context.Context, id sharedmodel.WorkloadID) error
	ListEvents(ctx context.Context, query model.HistoryQuery) ([]model.WorkloadEvent, error)
	ListExits(ctx context.Context, query model.HistoryQuery) ([]model.InstanceExit, error)
}

// HistoryService は、履歴の一覧の手順を組み立てる。
type HistoryService struct {
	history HistoryStore
}

// NewHistoryService は HistoryService を作る。
func NewHistoryService(history HistoryStore) *HistoryService {
	return &HistoryService{history: history}
}

// ListEvents は、Workload の状態の履歴を1ページ分返す。Workload が無ければ rule.ErrWorkloadNotFound。
func (svc *HistoryService) ListEvents(ctx context.Context, query model.HistoryQuery) (model.HistoryPage[model.WorkloadEvent], error) {
	if err := svc.history.CheckWorkload(ctx, query.WorkloadID); err != nil {
		return model.HistoryPage[model.WorkloadEvent]{}, fmt.Errorf("Workload の取得: %w", err)
	}
	events, err := svc.history.ListEvents(ctx, query)
	if err != nil {
		return model.HistoryPage[model.WorkloadEvent]{}, fmt.Errorf("状態の履歴の読み出し: %w", err)
	}
	return model.NewHistoryPage(events, query.Limit, func(event model.WorkloadEvent) model.HistoryCursor {
		return model.HistoryCursor{Time: event.Time, ID: event.ID}
	}), nil
}

// ListExits は、Workload の終わった Instance の記録を1ページ分返す。Workload が無ければ rule.ErrWorkloadNotFound。
func (svc *HistoryService) ListExits(ctx context.Context, query model.HistoryQuery) (model.HistoryPage[model.InstanceExit], error) {
	if err := svc.history.CheckWorkload(ctx, query.WorkloadID); err != nil {
		return model.HistoryPage[model.InstanceExit]{}, fmt.Errorf("Workload の取得: %w", err)
	}
	exits, err := svc.history.ListExits(ctx, query)
	if err != nil {
		return model.HistoryPage[model.InstanceExit]{}, fmt.Errorf("終わった Instance の読み出し: %w", err)
	}
	return model.NewHistoryPage(exits, query.Limit, func(exit model.InstanceExit) model.HistoryCursor {
		return model.HistoryCursor{Time: exit.FinishedAt, ID: exit.ID}
	}), nil
}
