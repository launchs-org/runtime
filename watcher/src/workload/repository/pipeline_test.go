//go:build dbtest

package repository

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/watcher/base/fixture"
	"github.com/launchs-org/watcher/workload/model"
)

// TestWorkloadRepository_Pipeline は、step と一緒の読み込み、始めた step を skipped にしないこと、終わりの記録、行の削除を確かめる。
func TestWorkloadRepository_Pipeline(test *testing.T) {
	db := fixture.OpenWithTenant(test, false)
	const pipelineID = "0190a1b2-0000-7000-8000-0000000000e1"
	exec := func(statement string, values ...any) {
		test.Helper()
		if err := db.Exec(statement, values...).Error; err != nil {
			test.Fatal(err)
		}
	}
	exec(`INSERT INTO pipelines (id, tenant_id, name, timeout_seconds, created_at, updated_at)
		VALUES (?, ?, 'ci', 60, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`, pipelineID, fixture.TenantID.String())
	err := db.Transaction(func(tx *gorm.DB) error {
		for index, id := range []string{fixture.WorkloadOne.String(), fixture.WorkloadTwo.String()} {
			if err := tx.Exec(`INSERT INTO workloads (id, tenant_id, name, type, spec_version, pipeline_id, step_index, created_at, updated_at)
				VALUES (?, ?, ?, 'job', 1, ?, ?, now(), now())`, id, fixture.TenantID.String(), []string{"ci-a", "ci-b"}[index], pipelineID, index).Error; err != nil {
				return err
			}
			if err := tx.Exec(`INSERT INTO specs (workload_id, version, image, image_digest, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds,
				retries, timeout_seconds, created_at) VALUES (?, 1, 'nginx', 'nginx@sha256:aa', 250, 256, 1024, 30, 0, 30, now())`, id).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		test.Fatal(err)
	}
	repo := NewWorkloadRepository(db)
	read := func() []model.Pipeline {
		test.Helper()
		pipelines, err := repo.ListPipelines(test.Context())
		if err != nil {
			test.Fatal(err)
		}
		return pipelines
	}
	pipelines := read()
	if len(pipelines) != 1 || len(pipelines[0].Steps) != 2 || pipelines[0].Steps[0].Name != "ci-a" ||
		!pipelines[0].Deadline.Equal(time.Date(2026, 12, 22, 0, 1, 0, 0, time.UTC)) {
		test.Fatalf("2 step のパイプラインのはずが %+v でした", pipelines)
	}
	exec("UPDATE workloads SET job_started_at = now() WHERE id = ?", fixture.WorkloadOne.String())
	decision := pipelines[0].Judge(time.Now())
	for _, closing := range decision.Closes {
		// 始める前と判断した後で、始めた記録が入った場合は、skipped にしない
		closing.State.Status = "skipped"
		if err := repo.CloseStep(test.Context(), closing.Step.ID, closing.State, closing.Step.EventOf(closing.State, time.Now())); err != nil {
			test.Fatal(err)
		}
	}
	steps := read()[0].Steps
	if steps[0].Finished || !steps[1].Finished || *steps[1].Status != "skipped" {
		test.Fatalf("始めていない step だけが skipped のはずが %+v でした", steps)
	}
	reason := "timeout"
	if err := repo.FinishPipeline(test.Context(), pipelines[0].ID, model.PipelineResult{Status: "failed", Reason: &reason, FinishedAt: time.Now()}); err != nil {
		test.Fatal(err)
	}
	if len(read()) != 0 {
		test.Fatal("終わったパイプラインは読まないはずです")
	}
	exec("UPDATE pipelines SET delete_requested_at = now()")
	if err := repo.DeletePipeline(test.Context(), pipelines[0].ID); err != nil || len(read()) != 1 {
		test.Fatalf("step が残る間は消さないはずが %v でした", err)
	}
	exec("DELETE FROM workloads")
	if err := repo.DeletePipeline(test.Context(), pipelines[0].ID); err != nil || len(read()) != 0 {
		test.Fatalf("step が消えたら消すはずが %v でした", err)
	}
}
