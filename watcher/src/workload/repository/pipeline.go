package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/workload/model"
)

// pipelinesTable は、操作するテーブルの名前。
const pipelinesTable = "pipelines"

// pipelineView は、watcher が読む pipelines の列と、Tenant が削除中かどうか。
type pipelineView struct {
	ID                string     `gorm:"column:id"`
	TenantID          string     `gorm:"column:tenant_id"`
	TimeoutSeconds    int        `gorm:"column:timeout_seconds"`
	DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
	FinishedAt        *time.Time `gorm:"column:finished_at"`
	CreatedAt         time.Time  `gorm:"column:created_at"`
	TenantDeleting    bool       `gorm:"column:tenant_deleting"`
}

// stepView は、step の列と、属するパイプライン。
type stepView struct {
	Job        jobView `gorm:"embedded"` // 埋め込みにしないのは、GORM が、外に出ない型の埋め込みを読まないため
	PipelineID string  `gorm:"column:pipeline_id"`
}

// ListPipelines は、判断の要るパイプライン(終わっていないものと、削除を受け付けたもの)を、step と一緒に返す。
func (repo *WorkloadRepository) ListPipelines(ctx context.Context) ([]model.Pipeline, error) {
	db := repo.db.WithContext(ctx)
	var views []pipelineView
	err := db.Table(pipelinesTable + " AS p").
		Select("p.id, p.tenant_id, p.timeout_seconds, p.delete_requested_at, p.finished_at, p.created_at, (t.delete_requested_at IS NOT NULL) AS tenant_deleting").
		Joins("JOIN tenants t ON t.id = p.tenant_id").
		Where("p.finished_at IS NULL OR p.delete_requested_at IS NOT NULL").Order("p.created_at, p.id").Find(&views).Error
	if err != nil {
		return nil, fmt.Errorf("pipelines の読み込み: %w", err)
	}
	if len(views) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(views))
	for _, view := range views {
		ids = append(ids, view.ID)
	}
	var steps []stepView
	err = db.Table(workloadsTable+" AS w").Select(jobColumns+", w.pipeline_id").Joins("JOIN tenants t ON t.id = w.tenant_id").
		Where("w.pipeline_id IN ?", ids).Order("w.step_index").Find(&steps).Error
	if err != nil {
		return nil, fmt.Errorf("step の読み込み: %w", err)
	}
	jobs := map[string][]model.Job{}
	for _, step := range steps {
		jobs[step.PipelineID] = append(jobs[step.PipelineID], step.Job.job())
	}
	pipelines := make([]model.Pipeline, 0, len(views))
	for _, view := range views {
		pipelines = append(pipelines, model.Pipeline{
			ID: sharedmodel.PipelineID(view.ID), TenantID: sharedmodel.TenantID(view.TenantID),
			DeleteRequested: view.DeleteRequestedAt != nil, TenantDeleting: view.TenantDeleting, Finished: view.FinishedAt != nil,
			Deadline: view.CreatedAt.Add(time.Duration(view.TimeoutSeconds) * time.Second), Steps: jobs[view.ID],
		})
	}
	return pipelines, nil
}

// CloseStep は、step を終わらせる。結果を記録した行は変えない。skipped にするのは、始めていない行だけ
// (reconciler の MarkJobStarted と、どちらか片方だけが通る)。
func (repo *WorkloadRepository) CloseStep(ctx context.Context, id sharedmodel.WorkloadID, state model.JobState, event *model.WorkloadEvent) error {
	reasons, err := json.Marshal(append([]model.Reason{}, state.Reasons...))
	if err != nil {
		return fmt.Errorf("reasons の変換: %w", err)
	}
	condition := func(tx *gorm.DB) *gorm.DB {
		tx = tx.Where("finished_at IS NULL")
		if state.Status == sharedmodel.WorkloadStatusSkipped {
			tx = tx.Where("job_started_at IS NULL")
		}
		return tx
	}
	return repo.updateWithEvent(ctx, id, event, condition, map[string]any{
		"status": state.Status, "reasons": gorm.Expr("?::jsonb", string(reasons)), "ready_count": state.ReadyCount,
		"observed_generation": state.ObservedGeneration, "finished_at": state.FinishedAt,
	})
}

// FinishPipeline は、終わったパイプラインの状態を書く。書いた後は変えない。
func (repo *WorkloadRepository) FinishPipeline(ctx context.Context, id sharedmodel.PipelineID, result model.PipelineResult) error {
	err := repo.db.WithContext(ctx).Table(pipelinesTable).Where("id = ? AND finished_at IS NULL", id.String()).Updates(map[string]any{
		"status": result.Status, "reason": result.Reason, "finished_at": result.FinishedAt,
	}).Error
	if err != nil {
		return fmt.Errorf("pipelines の状態の書き込み: %w", err)
	}
	return nil
}

// DeletePipeline は、削除を受け付けたパイプラインの行を、step と workspace の行が全部消えた後で消す。まだ残っていれば何もしない。
func (repo *WorkloadRepository) DeletePipeline(ctx context.Context, id sharedmodel.PipelineID) error {
	err := repo.db.WithContext(ctx).Table(pipelinesTable).
		Where("id = ? AND delete_requested_at IS NOT NULL", id.String()).
		Where("NOT EXISTS (SELECT 1 FROM workloads w WHERE w.pipeline_id = pipelines.id)").
		Where("NOT EXISTS (SELECT 1 FROM volumes v WHERE v.pipeline_id = pipelines.id)").
		Delete(&pipelineView{}).Error
	if err != nil {
		return fmt.Errorf("pipelines の行の削除: %w", err)
	}
	return nil
}
