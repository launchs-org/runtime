package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/launchs-org/watcher/base/table"

	"gorm.io/gorm"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/workload/model"
)

// jobView は、watcher が読む job の列。書き込みには使わない。
type jobView struct {
	ID                 string     `gorm:"column:id"`
	TenantID           string     `gorm:"column:tenant_id"`
	Name               string     `gorm:"column:name"`
	Generation         int64      `gorm:"column:generation"`
	DeleteRequestedAt  *time.Time `gorm:"column:delete_requested_at"`
	JobStartedAt       *time.Time `gorm:"column:job_started_at"`
	FinishedAt         *time.Time `gorm:"column:finished_at"`
	Status             *string    `gorm:"column:status"`
	Reasons            []byte     `gorm:"column:reasons"`
	ObservedGeneration *int64     `gorm:"column:observed_generation"`
	ReadyCount         *int       `gorm:"column:ready_count"`
	TenantDeleting     bool       `gorm:"column:tenant_deleting"`
}

// ListJobs は、DB にあるすべての job の Workload を、作った順に返す。
// only があれば、その ID のものだけ。
func (repo *WorkloadRepository) ListJobs(ctx context.Context, only ...sharedmodel.WorkloadID) ([]model.Job, error) {
	var views []jobView
	err := repo.db.WithContext(ctx).Table(workloadsTable+" AS w").
		Select(jobColumns).
		Joins("JOIN tenants t ON t.id = w.tenant_id").
		Where("w.type = ?", string(sharedmodel.WorkloadTypeJob)).Scopes(table.OnlyIDs("w.id", only)).Order("w.created_at, w.id").Find(&views).Error
	if err != nil {
		return nil, fmt.Errorf("job の読み込み: %w", err)
	}
	jobs := make([]model.Job, 0, len(views))
	for _, view := range views {
		jobs = append(jobs, view.job())
	}
	return jobs, nil
}

// jobColumns は、jobView に読む列。workloads(w)と tenants(t)を結合して使う。
const jobColumns = "w.id, w.tenant_id, w.name, w.generation, w.delete_requested_at, w.job_started_at, w.finished_at, w.status, w.reasons, " +
	"w.observed_generation, w.ready_count, (t.delete_requested_at IS NOT NULL) AS tenant_deleting"

// job は、読んだ行を model の値にする。reasons が読めなければ空として扱う(違えば、次の回で正しい値を書き直す)。
func (view jobView) job() model.Job {
	var reasons []model.Reason
	if err := json.Unmarshal(view.Reasons, &reasons); err != nil {
		reasons = nil
	}
	return model.Job{
		ID: sharedmodel.WorkloadID(view.ID), TenantID: sharedmodel.TenantID(view.TenantID), Name: view.Name, Generation: view.Generation,
		DeleteRequested: view.DeleteRequestedAt != nil, TenantDeleting: view.TenantDeleting, StartedAt: view.JobStartedAt,
		Finished: view.FinishedAt != nil, FinishedAt: view.FinishedAt, Status: view.Status, Reasons: reasons,
		ObservedGeneration: view.ObservedGeneration, ReadyCount: view.ReadyCount,
	}
}

// UpdateJobState は、job の状態と結果を1回の更新で書く。結果を記録した行は、変えない。
func (repo *WorkloadRepository) UpdateJobState(ctx context.Context, id sharedmodel.WorkloadID, state model.JobState, event *model.WorkloadEvent) error {
	reasons, err := json.Marshal(append([]model.Reason{}, state.Reasons...))
	if err != nil {
		return fmt.Errorf("reasons の変換: %w", err)
	}
	return repo.updateWithEvent(ctx, id, event, func(tx *gorm.DB) *gorm.DB { return tx.Where("finished_at IS NULL") }, map[string]any{
		"status": state.Status, "reasons": gorm.Expr("?::jsonb", string(reasons)), "ready_count": state.ReadyCount,
		"observed_generation": state.ObservedGeneration, "exit_code": state.ExitCode, "output": state.Output, "finished_at": state.FinishedAt,
	})
}
