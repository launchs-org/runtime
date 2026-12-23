//go:build dbtest

package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"

	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// buildJob は、job の Workload と Spec を作る。
func (fixture *workloadFixture) buildJob(test *testing.T, tenantID sharedmodel.TenantID, name string) (model.Workload, model.SpecRecord) {
	test.Helper()
	retries := 0
	request, err := model.NewWorkloadRequest(model.WorkloadInput{Name: name, Type: "job", Spec: model.SpecInput{Image: "nginx:1.27", Retries: &retries}}, testLimits())
	if err != nil {
		test.Fatal(err)
	}
	id, err := model.NewWorkloadID()
	if err != nil {
		test.Fatal(err)
	}
	spec, err := request.Spec().Publish(1, rule.ImageDigest("docker.io/library/nginx@sha256:aaa"), time.Now()).Record(id, fixture.cipher.Seal)
	if err != nil {
		test.Fatal(err)
	}
	return model.NewWorkload(id, tenantID, request, time.Now()), spec
}

// TestWorkloadRepository_Job は、job の保存と読み出し、終わった job を数の上限に数えないことを確かめる。
func TestWorkloadRepository_Job(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 1)
	job, spec := fixture.buildJob(test, tenant.ID(), "migrate")
	if err := fixture.repo.Create(test.Context(), job, spec); err != nil {
		test.Fatal(err)
	}
	got, err := fixture.repo.Get(test.Context(), job.ID())
	if err != nil || got.Count() != nil || got.Status() != model.WorkloadRunning {
		test.Fatalf("台数の無い running の job のはずが %+v、%v でした", got.Record(), err)
	}
	stored, err := fixture.repo.GetSpec(test.Context(), job.ID(), 1)
	if err != nil || *stored.Retries() != 0 || *stored.TimeoutSeconds() != 3600 || stored.DeployTimeoutSeconds() != 0 {
		test.Fatalf("job の項目が読めるはずが %v でした", err)
	}

	// 実行中の job は数える
	next, nextSpec := fixture.buildJob(test, tenant.ID(), "batch")
	if err := fixture.repo.Create(test.Context(), next, nextSpec); !errors.Is(err, model.ErrQuotaExceeded) {
		test.Fatalf("実行中は数えるので ErrQuotaExceeded のはずが %v でした", err)
	}
	// 終わったら数えない(finished_at は watcher の列)
	if err := fixture.db.Exec("UPDATE workloads SET finished_at = now(), status = 'succeeded', observed_generation = 1 WHERE id = ?", job.ID().String()).Error; err != nil {
		test.Fatal(err)
	}
	if err := fixture.repo.Create(test.Context(), next, nextSpec); err != nil {
		test.Errorf("終わった job は数えないはずが %v でした", err)
	}
}
