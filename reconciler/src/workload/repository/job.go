package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// stepWaitingSQL は、同じパイプラインの前の step に、成功していないものがあるか。step でなければ false。
const stepWaitingSQL = `EXISTS (SELECT 1 FROM workloads earlier WHERE earlier.pipeline_id = w.pipeline_id AND earlier.step_index < w.step_index
	AND (earlier.finished_at IS NULL OR earlier.status IS DISTINCT FROM 'succeeded'))`

// pipelineDeadlineSQL は、パイプライン p の制限時間の時刻。
const pipelineDeadlineSQL = "p.created_at + make_interval(secs => p.timeout_seconds)"

// jobTurnColumns は、step の順番と制限時間の列。step でなければ pipeline_deadline は NULL。
const jobTurnColumns = stepWaitingSQL + " AS step_waiting, " + pipelineDeadlineSQL + " AS pipeline_deadline"

// jobView は、job を読む行。
type jobView struct {
	Workload         workloadView `gorm:"embedded"` // 埋め込みにしないのは、GORM が、外に出ない型の埋め込みを読まないため
	StepWaiting      bool         `gorm:"column:step_waiting"`
	PipelineDeadline *time.Time   `gorm:"column:pipeline_deadline"`
}

// ListJobs は、すべての job の Workload を、作った順に返す。
func (repo *WorkloadRepository) ListJobs(ctx context.Context) ([]model.JobRecord, error) {
	var views []jobView
	err := repo.query(ctx, sharedmodel.WorkloadTypeJob).Joins("LEFT JOIN pipelines p ON p.id = w.pipeline_id").
		Select(workloadColumns + ", " + jobTurnColumns).Order("w.created_at, w.id").Find(&views).Error
	if err != nil {
		return nil, fmt.Errorf("job の読み込み: %w", err)
	}
	records := make([]model.JobRecord, 0, len(views))
	for _, view := range views {
		record := model.JobRecord{WorkloadRecord: view.Workload.record(), StartedAt: view.Workload.JobStartedAt, FinishedAt: view.Workload.FinishedAt}
		if view.PipelineDeadline != nil {
			record.Step = &model.JobTurn{Waiting: view.StepWaiting, Deadline: *view.PipelineDeadline}
		}
		records = append(records, record)
	}
	return records, nil
}

// MarkJobStarted は、job の実行を始めることを DB に残す(job_started_at。最初の時刻を残す)。
// 行が消えたか、Workload か Tenant が削除中か、結果が記録済みなら false で、実行を始めてはいけない。
// パイプラインの step は、前の step が全部成功していて、パイプラインが終わっておらず、制限時間の前でなければ false。
// 1つの UPDATE で確かめて書くので、watcher が step を skipped にする更新(job_started_at が NULL の行だけ)と、どちらか片方だけが通る。
// 書く列は reconciler の列の1つだけ(他の列は runner と watcher のもの)。
func (repo *WorkloadRepository) MarkJobStarted(ctx context.Context, id sharedmodel.WorkloadID, now time.Time) (bool, error) {
	result := repo.db.WithContext(ctx).Exec(
		"UPDATE workloads AS w SET job_started_at = COALESCE(w.job_started_at, ?) FROM tenants t "+
			"WHERE t.id = w.tenant_id AND w.id = ? AND w.delete_requested_at IS NULL AND w.finished_at IS NULL AND t.delete_requested_at IS NULL "+
			"AND (w.pipeline_id IS NULL OR (NOT "+stepWaitingSQL+" AND EXISTS (SELECT 1 FROM pipelines p WHERE p.id = w.pipeline_id "+
			"AND p.delete_requested_at IS NULL AND p.finished_at IS NULL AND "+pipelineDeadlineSQL+" > ?)))",
		now, id.String(), now)
	if result.Error != nil {
		return false, fmt.Errorf("job を始めた記録: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}

// JobWanted は、job の行がまだあり、Workload も Tenant も削除を受け付けておらず、結果が記録されていないかを返す。
func (repo *WorkloadRepository) JobWanted(ctx context.Context, id sharedmodel.WorkloadID) (bool, error) {
	var count int64
	err := repo.query(ctx, sharedmodel.WorkloadTypeJob).
		Where("w.id = ? AND w.delete_requested_at IS NULL AND w.finished_at IS NULL AND t.delete_requested_at IS NULL", id.String()).Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("job の確認: %w", err)
	}
	return count > 0, nil
}
