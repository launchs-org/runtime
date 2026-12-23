// Package repository は、watcher が書いた履歴のテーブルを読む。
package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/history/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// workloadEventView は、workload_events から読む行。書くのは watcher だけなので、TableName を持たせず、読むときに Table で指す。
type workloadEventView struct {
	ID                 int64     `gorm:"column:id"`
	Time               time.Time `gorm:"column:time"`
	PreviousStatus     *string   `gorm:"column:previous_status"`
	PreviousReadyCount *int      `gorm:"column:previous_ready_count"`
	Status             string    `gorm:"column:status"`
	ReadyCount         int       `gorm:"column:ready_count"`
	Count              *int      `gorm:"column:count"`
	SpecVersion        int       `gorm:"column:spec_version"`
	RestartGeneration  *int      `gorm:"column:restart_generation"`
	Reasons            []byte    `gorm:"column:reasons"`
}

// instanceExitView は、instance_exits から読む行。書くのは watcher だけ。
type instanceExitView struct {
	ID          int64      `gorm:"column:id"`
	Instance    string     `gorm:"column:instance"`
	SpecVersion int        `gorm:"column:spec_version"`
	StartedAt   *time.Time `gorm:"column:started_at"`
	FinishedAt  time.Time  `gorm:"column:finished_at"`
	ExitCode    *int       `gorm:"column:exit_code"`
	Reason      string     `gorm:"column:reason"`
}

// HistoryRepository は、状態の履歴と、終わった Instance の記録を読む。
type HistoryRepository struct {
	db *gorm.DB
}

// NewHistoryRepository は HistoryRepository を作る。
func NewHistoryRepository(db *gorm.DB) *HistoryRepository {
	return &HistoryRepository{db: db}
}

// CheckWorkload は、Workload があるかを確かめる。無ければ rule.ErrWorkloadNotFound。
func (repo *HistoryRepository) CheckWorkload(ctx context.Context, id sharedmodel.WorkloadID) error {
	_, err := table.WorkloadTenant(repo.db.WithContext(ctx), id)
	return err
}

// ListEvents は、状態の履歴を新しい順に、続きがあるかを知るために Limit より1件多く返す。
func (repo *HistoryRepository) ListEvents(ctx context.Context, query model.HistoryQuery) ([]model.WorkloadEvent, error) {
	var views []workloadEventView
	page := repo.db.WithContext(ctx).Table("workload_events").Where("workload_id = ?", query.WorkloadID.String())
	if query.After != nil {
		page = page.Where("(time, id) < (?, ?)", query.After.Time, query.After.ID)
	}
	if err := page.Order("time DESC, id DESC").Limit(query.Limit + 1).Find(&views).Error; err != nil {
		return nil, fmt.Errorf("workload_events の読み込み: %w", err)
	}
	events := make([]model.WorkloadEvent, 0, len(views))
	for _, view := range views {
		events = append(events, model.WorkloadEvent{
			ID: view.ID, Time: view.Time.UTC(), PreviousStatus: view.PreviousStatus, PreviousReadyCount: view.PreviousReadyCount,
			Status: view.Status, ReadyCount: view.ReadyCount, Count: view.Count, SpecVersion: view.SpecVersion,
			RestartGeneration: view.RestartGeneration, Reasons: json.RawMessage(view.Reasons),
		})
	}
	return events, nil
}

// ListExits は、終わった Instance の記録を、終わったのが新しい順に、Limit より1件多く返す。
func (repo *HistoryRepository) ListExits(ctx context.Context, query model.HistoryQuery) ([]model.InstanceExit, error) {
	var views []instanceExitView
	page := repo.db.WithContext(ctx).Table("instance_exits").Where("workload_id = ?", query.WorkloadID.String())
	if query.After != nil {
		page = page.Where("(finished_at, id) < (?, ?)", query.After.Time, query.After.ID)
	}
	if err := page.Order("finished_at DESC, id DESC").Limit(query.Limit + 1).Find(&views).Error; err != nil {
		return nil, fmt.Errorf("instance_exits の読み込み: %w", err)
	}
	exits := make([]model.InstanceExit, 0, len(views))
	for _, view := range views {
		exits = append(exits, model.InstanceExit{
			ID: view.ID, Instance: view.Instance, SpecVersion: view.SpecVersion, StartedAt: view.StartedAt,
			FinishedAt: view.FinishedAt.UTC(), ExitCode: view.ExitCode, Reason: view.Reason,
		})
	}
	return exits, nil
}
