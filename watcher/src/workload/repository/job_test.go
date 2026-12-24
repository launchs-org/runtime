//go:build dbtest

package repository

import (
	"testing"
	"time"

	"github.com/launchs-org/watcher/base/fixture"

	"gorm.io/gorm"

	"github.com/launchs-org/watcher/workload/model"
)

// TestWorkloadRepository_Jobs は、job の読み込みと、結果の記録(記録した行は変えない)を確かめる。
func TestWorkloadRepository_Jobs(test *testing.T) {
	db := fixture.OpenWithWorkloads(test)
	repo := NewWorkloadRepository(db)
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`INSERT INTO workloads (id, tenant_id, name, type, spec_version, created_at, updated_at)
			VALUES (?, ?, 'batch', 'job', 1, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`, "0190a1b2-0000-7000-8000-0000000000cc", fixture.TenantID.String()).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO specs (workload_id, version, image, image_digest, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds,
			retries, timeout_seconds, created_at) VALUES (?, 1, 'nginx', 'nginx@sha256:aa', 250, 256, 1024, 30, 3, 60, '2026-12-22 00:00:00+00')`,
			"0190a1b2-0000-7000-8000-0000000000cc").Error
	})
	if err != nil {
		test.Fatal(err)
	}
	jobs, err := repo.ListJobs(test.Context())
	if err != nil || len(jobs) == 0 {
		test.Fatalf("job が読めるはずが %d 件、%v でした", len(jobs), err)
	}
	job := jobs[0]
	finished, code := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC), 7
	state := model.JobState{Status: model.JobFailed, Reasons: []model.Reason{{Code: "job_failed", Message: "失敗"}}, ObservedGeneration: 1, ExitCode: &code, FinishedAt: &finished}
	if err := repo.UpdateJobState(test.Context(), job.ID, state, nil); err != nil {
		test.Fatal(err)
	}
	changed := state
	changed.Status = model.JobSucceeded
	if err := repo.UpdateJobState(test.Context(), job.ID, changed, nil); err != nil {
		test.Fatal(err)
	}
	jobs, err = repo.ListJobs(test.Context())
	if err != nil || !jobs[0].Finished || *jobs[0].Status != model.JobFailed || len(jobs[0].Reasons) != 1 {
		test.Fatalf("最初の結果が残るはずが %+v、%v でした", jobs[0], err)
	}
}
