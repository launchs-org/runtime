//go:build dbtest

package repository

import (
	"testing"
	"time"

	"github.com/launchs-org/reconciler/base/fixture"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TestWorkloadRepository_Jobs は、job の読み込みと、始めた記録(最初の時刻を残す。削除中と記録済みは始めない)を確かめる。
func TestWorkloadRepository_Jobs(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	fixture.InsertTenant(test, db, fixture.ReadyTenantID, "ready", nil)
	fixture.InsertTenant(test, db, fixture.DeletingTenantID, "ready", "2026-12-22 01:00:00+00")
	const jobID, goneID, orphanID = "0190a1b2-0000-7000-8000-0000000000b1", "0190a1b2-0000-7000-8000-0000000000b2", "0190a1b2-0000-7000-8000-0000000000b3"
	fixture.InsertWorkload(test, db, jobID, fixture.ReadyTenantID, "batch", "job", `[]`, nil)
	fixture.InsertWorkload(test, db, goneID, fixture.ReadyTenantID, "going", "job", `[]`, "2026-12-22 02:00:00+00")
	fixture.InsertWorkload(test, db, orphanID, fixture.DeletingTenantID, "orphan", "job", `[]`, nil)
	if err := db.Exec("UPDATE specs SET retries = 2, timeout_seconds = 60, deploy_timeout_seconds = NULL").Error; err != nil {
		test.Fatal(err)
	}
	repo := NewWorkloadRepository(db)

	records, err := repo.ListJobs(test.Context())
	if err != nil || len(records) != 3 {
		test.Fatalf("job が 3 件のはずが %d 件、%v でした", len(records), err)
	}
	for _, record := range records {
		if record.Spec == nil || record.Spec.Retries != 2 || record.Spec.TimeoutSeconds != 60 || record.StartedAt != nil || record.FinishedAt != nil {
			test.Fatalf("job の項目が読めるはずが %+v でした", record)
		}
	}
	first := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	for _, at := range []time.Time{first, first.Add(time.Hour)} {
		if ok, err := repo.MarkJobStarted(test.Context(), jobID, at); !ok || err != nil {
			test.Fatalf("始められるはずが %v、%v でした", ok, err)
		}
	}
	var started time.Time
	if err := db.Raw("SELECT job_started_at FROM workloads WHERE id = ?", jobID).Scan(&started).Error; err != nil || !started.Equal(first) {
		test.Errorf("最初の時刻が残るはずが %v、%v でした", started, err)
	}
	for _, id := range []sharedmodel.WorkloadID{goneID, orphanID, "0190a1b2-0000-7000-8000-0000000000ff"} {
		if ok, err := repo.MarkJobStarted(test.Context(), id, first); ok || err != nil {
			test.Errorf("削除中や無い行は始めないはずが %v、%v でした", ok, err)
		}
	}
	if err := db.Exec("UPDATE workloads SET finished_at = now() WHERE id = ?", jobID).Error; err != nil {
		test.Fatal(err)
	}
	if ok, err := repo.MarkJobStarted(test.Context(), jobID, first); ok || err != nil {
		test.Errorf("記録済みは始めないはずが %v、%v でした", ok, err)
	}
}
