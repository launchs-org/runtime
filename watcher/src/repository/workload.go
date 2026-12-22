package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

// workloadsTable は、操作するテーブルの名前。
// 行の構造体(TableName を持つ型)を作らないのは、watcher が書く列の更新を、列を指定した Updates だけで行い、
// 他の列(runner の列)に触れる余地を無くすため。
const workloadsTable = "workloads"

// workloadView は、watcher が読む workloads の列と、Tenant が削除中かどうか。書き込みには使わない。
type workloadView struct {
	ID                  string     `gorm:"column:id"`
	TenantID            string     `gorm:"column:tenant_id"`
	Name                string     `gorm:"column:name"`
	Count               *int       `gorm:"column:count"`
	SpecVersion         int        `gorm:"column:spec_version"`
	Generation          int64      `gorm:"column:generation"`
	DeleteRequestedAt   *time.Time `gorm:"column:delete_requested_at"`
	Status              *string    `gorm:"column:status"`
	Reasons             []byte     `gorm:"column:reasons"`
	ObservedSpecVersion *int       `gorm:"column:observed_spec_version"`
	ObservedGeneration  *int64     `gorm:"column:observed_generation"`
	ReadyCount          *int       `gorm:"column:ready_count"`
	TenantDeleting      bool       `gorm:"column:tenant_deleting"`
}

// workloadColumns は、workloadView に読む列。
const workloadColumns = "w.id, w.tenant_id, w.name, w.count, w.spec_version, w.generation, w.delete_requested_at, w.status, w.reasons, " +
	"w.observed_spec_version, w.observed_generation, w.ready_count, (t.delete_requested_at IS NOT NULL) AS tenant_deleting"

// WorkloadRepository は、Workload の状態の読み書き。
type WorkloadRepository struct {
	db *gorm.DB
}

// NewWorkloadRepository は WorkloadRepository を作る。
func NewWorkloadRepository(db *gorm.DB) *WorkloadRepository {
	return &WorkloadRepository{db: db}
}

// List は、DB にあるすべての long_running の Workload を作った順に返す(job は段階 4)。
func (repo *WorkloadRepository) List(ctx context.Context) ([]model.Workload, error) {
	var views []workloadView
	err := repo.db.WithContext(ctx).Table(workloadsTable+" AS w").Select(workloadColumns).
		Joins("JOIN tenants t ON t.id = w.tenant_id").
		Where("w.type = ?", string(sharedmodel.WorkloadTypeLongRunning)).Order("w.created_at, w.id").Find(&views).Error
	if err != nil {
		return nil, fmt.Errorf("workloads の読み込み: %w", err)
	}
	workloads := make([]model.Workload, 0, len(views))
	for _, view := range views {
		workloads = append(workloads, view.workload())
	}
	return workloads, nil
}

// workload は、読んだ行を model の値にする。reasons が読めなければ、空ではないものとして扱い、次の回で正しい値を書き直す。
func (view workloadView) workload() model.Workload {
	var reasons []json.RawMessage
	reasonsEmpty := json.Unmarshal(view.Reasons, &reasons) == nil && len(reasons) == 0
	workload := model.Workload{
		ID: sharedmodel.WorkloadID(view.ID), TenantID: sharedmodel.TenantID(view.TenantID), Name: view.Name,
		SpecVersion: view.SpecVersion, Generation: view.Generation, DeleteRequested: view.DeleteRequestedAt != nil,
		TenantDeleting: view.TenantDeleting, Status: view.Status, ReasonsEmpty: reasonsEmpty,
		ObservedSpecVersion: view.ObservedSpecVersion, ObservedGeneration: view.ObservedGeneration, ReadyCount: view.ReadyCount,
	}
	if view.Count != nil {
		workload.Count = *view.Count
	}
	return workload
}

// UpdateState は、判断した状態を1回の更新で書く。runner の列(updated_at を含む)には触れない。
// reasons は、段階 2 では常に空の配列(degraded と理由は段階 3)。
// observed_generation は、判断に使った行を読んだときの generation を、呼ぶ側が渡す(書くときに読み直した値は入れない)。
// すでにもっと新しい generation の判断が書かれていれば書かない(複数のリーダーが重なったとき、古い判断が新しい判断を上書きしないため)。
func (repo *WorkloadRepository) UpdateState(ctx context.Context, id sharedmodel.WorkloadID, state model.WorkloadState) error {
	err := repo.db.WithContext(ctx).Table(workloadsTable).Where("id = ? AND (observed_generation IS NULL OR observed_generation <= ?)", id.String(), state.ObservedGeneration).Updates(map[string]any{
		"status": state.Status, "reasons": gorm.Expr("?::jsonb", "[]"), "ready_count": state.ReadyCount,
		"observed_spec_version": state.ObservedSpecVersion, "observed_generation": state.ObservedGeneration,
	}).Error
	if err != nil {
		return fmt.Errorf("workloads の状態の書き込み: %w", err)
	}
	return nil
}

// Delete は、消え終わった Workload の行を消す。specs は外部キーの CASCADE で一緒に消える。
// 削除を受け付けた行だけを消す(受け付けていない行を、誤って消さないため)。
func (repo *WorkloadRepository) Delete(ctx context.Context, id sharedmodel.WorkloadID) error {
	err := repo.db.WithContext(ctx).Table(workloadsTable).Where("id = ? AND delete_requested_at IS NOT NULL", id.String()).Delete(&workloadView{}).Error
	if err != nil {
		return fmt.Errorf("workloads の行の削除: %w", err)
	}
	return nil
}
