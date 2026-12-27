package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// pipelineView は、API で返すために読む行。書き込みには使わない。
type pipelineView struct {
	ID                string     `gorm:"column:id"`
	TenantID          string     `gorm:"column:tenant_id"`
	Name              string     `gorm:"column:name"`
	TimeoutSeconds    int        `gorm:"column:timeout_seconds"`
	WorkspaceSizeGiB  *int       `gorm:"column:workspace_size_gib"`
	WorkspacePath     *string    `gorm:"column:workspace_path"`
	DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
	CreatedAt         time.Time  `gorm:"column:created_at"`
	UpdatedAt         time.Time  `gorm:"column:updated_at"`
	Status            *string    `gorm:"column:status"`
	Reason            *string    `gorm:"column:reason"`
	FinishedAt        *time.Time `gorm:"column:finished_at"`
	TenantDeleting    bool       `gorm:"column:tenant_deleting"`
}

// PipelineRepository は、runner が使う pipelines テーブルの操作。step の Workload と workspace の Volume も、
// 同じトランザクションで作り、削除を受け付ける。
type PipelineRepository struct {
	db *gorm.DB
}

// NewPipelineRepository は PipelineRepository を作る。
func NewPipelineRepository(db *gorm.DB) *PipelineRepository {
	return &PipelineRepository{db: db}
}

// pipelineQuery は、パイプラインを Tenant の状態つきで読む問い合わせ。
func pipelineQuery(db *gorm.DB) *gorm.DB {
	return db.Table("pipelines AS p").Select("p.*, (t.delete_requested_at IS NOT NULL) AS tenant_deleting").
		Joins("JOIN tenants AS t ON t.id = p.tenant_id")
}

// record は、読んだ行を model の値にする。
func (view pipelineView) record() model.PipelineRecord {
	record := model.PipelineRecord{
		ID: sharedmodel.PipelineID(view.ID), TenantID: sharedmodel.TenantID(view.TenantID), Name: view.Name,
		TimeoutSeconds: view.TimeoutSeconds, DeleteRequestedAt: table.UTCPointer(view.DeleteRequestedAt),
		CreatedAt: view.CreatedAt.UTC(), UpdatedAt: view.UpdatedAt.UTC(), Status: view.Status, Reason: view.Reason,
		FinishedAt: table.UTCPointer(view.FinishedAt), TenantDeleting: view.TenantDeleting,
	}
	if view.WorkspaceSizeGiB != nil && view.WorkspacePath != nil {
		record.Workspace = &model.Workspace{SizeGiB: *view.WorkspaceSizeGiB, Path: *view.WorkspacePath}
	}
	return record
}

// withSteps は、読んだ行に、step の Workload を実行順に付けて、model の値にする。
func withSteps(db *gorm.DB, views []pipelineView) ([]model.Pipeline, error) {
	ids := make([]string, 0, len(views))
	for _, view := range views {
		ids = append(ids, view.ID)
	}
	var stepViews []workloadView
	if len(ids) > 0 {
		if err := workloadQuery(db).Where("w.pipeline_id IN ?", ids).Order("w.step_index").Find(&stepViews).Error; err != nil {
			return nil, fmt.Errorf("step の読み込み: %w", err)
		}
	}
	steps := map[string][]model.Workload{}
	for _, view := range stepViews {
		record, err := view.record()
		if err != nil {
			return nil, err
		}
		steps[*view.PipelineID] = append(steps[*view.PipelineID], model.RestoreWorkload(record))
	}
	pipelines := make([]model.Pipeline, 0, len(views))
	for _, view := range views {
		pipelines = append(pipelines, model.RestorePipeline(view.record(), steps[view.ID]))
	}
	return pipelines, nil
}

// Get は、パイプラインと step を読む。無ければ model.ErrPipelineNotFound。
func (repo *PipelineRepository) Get(ctx context.Context, id sharedmodel.PipelineID) (model.Pipeline, error) {
	return readPipeline(repo.db.WithContext(ctx), id)
}

// readPipeline は、Get の本体。削除の受け付けと同じトランザクションの中でも使う。
func readPipeline(db *gorm.DB, id sharedmodel.PipelineID) (model.Pipeline, error) {
	var view pipelineView
	if err := pipelineQuery(db).Where("p.id = ?", id.String()).Take(&view).Error; err != nil {
		return model.Pipeline{}, table.MissingAs(err, model.ErrPipelineNotFound, "pipelines の読み込み")
	}
	pipelines, err := withSteps(db, []pipelineView{view})
	if err != nil {
		return model.Pipeline{}, err
	}
	return pipelines[0], nil
}

// List は、Tenant の中のパイプラインを、作った順に cursor の続きから最大 limit 件読む。Tenant が無ければ rule.ErrTenantNotFound。
func (repo *PipelineRepository) List(ctx context.Context, tenantID sharedmodel.TenantID, after *model.PipelineCursor, limit int) ([]model.Pipeline, error) {
	db := repo.db.WithContext(ctx)
	if _, err := table.TenantDeleting(db, tenantID); err != nil {
		return nil, err
	}
	query := pipelineQuery(db).Where("p.tenant_id = ?", tenantID.String()).Order("p.created_at, p.id").Limit(limit)
	if after != nil {
		query = query.Where("(p.created_at, p.id) > (?, ?)", after.CreatedAt, after.ID.String())
	}
	var views []pipelineView
	if err := query.Find(&views).Error; err != nil {
		return nil, fmt.Errorf("pipelines の一覧の読み込み: %w", err)
	}
	return withSteps(db, views)
}
