//go:build dbtest

package repository

import (
	"testing"
	"time"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/reconciler/base/fixture"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TestJobRepository_Pipeline は、前の step が成功するまで次を始められず、制限時間とパイプラインの終わりの後は始められないことを確かめる。
func TestJobRepository_Pipeline(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	const pipelineID = "0190a1b2-0000-7000-8000-0000000000e1"
	const first, second = sharedmodel.WorkloadID("0190a1b2-0000-7000-8000-0000000000a1"), sharedmodel.WorkloadID("0190a1b2-0000-7000-8000-0000000000a2")
	created := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	fixture.InsertTenant(test, db, fixture.ReadyTenantID, "ready", nil)
	fixture.ExecAll(test, db, `INSERT INTO pipelines (id, tenant_id, name, timeout_seconds, created_at, updated_at)
		VALUES ('`+pipelineID+`', '`+fixture.ReadyTenantID+`', 'ci', 60, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`)
	for index, id := range []sharedmodel.WorkloadID{first, second} {
		fixture.InsertWorkload(test, db, id.String(), fixture.ReadyTenantID, []string{"ci-a", "ci-b"}[index], "job", "[]", nil)
		if err := db.Exec("UPDATE specs SET retries = 0, timeout_seconds = 30, deploy_timeout_seconds = NULL WHERE workload_id = ?", id.String()).Error; err != nil {
			test.Fatal(err)
		}
		if err := db.Exec("UPDATE workloads SET pipeline_id = ?, step_index = ? WHERE id = ?", pipelineID, index, id.String()).Error; err != nil {
			test.Fatal(err)
		}
	}
	repo := NewWorkloadRepository(db)
	start := func(id sharedmodel.WorkloadID, after time.Duration) bool {
		test.Helper()
		started, err := repo.MarkJobStarted(test.Context(), id, created.Add(after))
		if err != nil {
			test.Fatal(err)
		}
		return started
	}
	records, err := repo.ListJobs(test.Context())
	if err != nil || len(records) != 2 || records[0].Step == nil || records[0].Step.Waiting || !records[1].Step.Waiting ||
		!records[1].Step.Deadline.Equal(created.Add(time.Minute)) {
		test.Fatalf("2 つ目だけが順番待ちのはずが %+v、%v でした", records, err)
	}
	if start(second, 0) {
		test.Error("前の step が終わるまで始められないはずです")
	}
	if !start(first, 59*time.Second) || start(first, time.Minute) {
		test.Error("制限時間の前だけ始められるはずです")
	}
	fixture.ExecAll(test, db, "UPDATE workloads SET finished_at = now(), status = 'failed' WHERE id = '"+first.String()+"'")
	if start(second, 0) {
		test.Error("前の step が失敗したら始められないはずです")
	}
	fixture.ExecAll(test, db, "UPDATE workloads SET status = 'succeeded' WHERE id = '"+first.String()+"'")
	if !start(second, 0) {
		test.Error("前の step が成功したら始められるはずです")
	}
	fixture.ExecAll(test, db, "UPDATE pipelines SET finished_at = now(), status = 'failed'")
	if start(second, 0) {
		test.Error("終わったパイプラインの step は始められないはずです")
	}
}
