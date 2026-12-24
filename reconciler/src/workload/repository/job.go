package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// ListJobs は、すべての job の Workload を、作った順に返す。
func (repo *WorkloadRepository) ListJobs(ctx context.Context) ([]model.JobRecord, error) {
	var views []workloadView
	if err := repo.query(ctx, sharedmodel.WorkloadTypeJob).Select(workloadColumns).Order("w.created_at, w.id").Find(&views).Error; err != nil {
		return nil, fmt.Errorf("job の読み込み: %w", err)
	}
	records := make([]model.JobRecord, 0, len(views))
	for _, view := range views {
		records = append(records, model.JobRecord{WorkloadRecord: view.record(), StartedAt: view.JobStartedAt, FinishedAt: view.FinishedAt})
	}
	return records, nil
}

// MarkJobStarted は、job の実行を始めることを DB に残す(job_started_at。最初の時刻を残す)。
// 行が消えたか、Workload か Tenant が削除中か、結果が記録済みなら false で、実行を始めてはいけない。
// 書く列は reconciler の列の1つだけ(他の列は runner と watcher のもの)。
func (repo *WorkloadRepository) MarkJobStarted(ctx context.Context, id sharedmodel.WorkloadID, now time.Time) (bool, error) {
	result := repo.db.WithContext(ctx).Exec(
		"UPDATE workloads AS w SET job_started_at = COALESCE(w.job_started_at, ?) FROM tenants t "+
			"WHERE t.id = w.tenant_id AND w.id = ? AND w.delete_requested_at IS NULL AND w.finished_at IS NULL AND t.delete_requested_at IS NULL",
		now, id.String())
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
