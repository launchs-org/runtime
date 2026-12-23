//go:build dbtest

package repository

import (
	"testing"
	"time"

	"github.com/launchs-org/runner/workload/model"
)

// TestWorkloadRepository_RestartDuringDeploy は、デプロイの途中に来た再起動がロックを待ち、
// デプロイの版と再起動の回数の両方が残り、generation が 2 増える(どの変更も消えない)ことを確かめる。
func TestWorkloadRepository_RestartDuringDeploy(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	entered, release := make(chan struct{}), make(chan struct{})
	deployResult, restartResult := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, holdingPlan(fixture.deployPlan(test, "v2", nil), entered, release))
		deployResult <- err
	}()
	<-entered
	go func() {
		_, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error {
			return target.Restart(time.Now())
		})
		restartResult <- err
	}()
	waitForLockWait(test, fixture.db)
	assertStillWaiting(test, restartResult, "再起動")
	close(release)
	for _, results := range []chan error{deployResult, restartResult} {
		if err := resultOf(test, results); err != nil {
			test.Fatal(err)
		}
	}
	got, err := fixture.repo.Get(test.Context(), workload.ID())
	if err != nil || got.SpecVersion() != 2 || *got.RestartGeneration() != 1 || got.Record().Generation != 3 {
		test.Errorf("版 2、再起動 1、generation 3 のはずが %+v、%v でした", got.Record(), err)
	}
}

// TestWorkloadRepository_RestartKeepsWatcherColumns は、再起動が runner の列だけを書き、watcher の列(status など)を変えないことを確かめる。
func TestWorkloadRepository_RestartKeepsWatcherColumns(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	if err := fixture.db.Exec("UPDATE workloads SET status = 'running', ready_count = 2, observed_spec_version = 1, observed_generation = 1, settled_generation = 1 WHERE id = ?", workload.ID().String()).Error; err != nil {
		test.Fatal(err)
	}
	restarted, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error { return target.Restart(time.Now()) })
	if err != nil {
		test.Fatal(err)
	}
	var settled int64
	if err := fixture.db.Raw("SELECT settled_generation FROM workloads WHERE id = ?", workload.ID().String()).Scan(&settled).Error; err != nil || settled != 1 {
		test.Errorf("settled_generation は変わらないはずが %d、%v でした", settled, err)
	}
	if restarted.Status() != model.WorkloadProgressing {
		test.Errorf("見直すまでは progressing のはずが %v でした", restarted.Status())
	}
}

// TestSpecRow_HealthCheckNull は、ヘルスチェックを省いた Spec が NULL で保存され、読み戻しても省いたままであることを確かめる。
func TestSpecRow_HealthCheckNull(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	var isNull bool
	if err := fixture.db.Raw("SELECT health_check IS NULL FROM specs WHERE workload_id = ? AND version = 1", workload.ID().String()).Scan(&isNull).Error; err != nil || !isNull {
		test.Errorf("省いたヘルスチェックは NULL のはずが %v、%v でした", isNull, err)
	}
	spec, err := fixture.repo.GetSpec(test.Context(), workload.ID(), 1)
	if err != nil || !spec.HealthCheck().IsEmpty() {
		test.Errorf("省いたままのはずが %v でした", err)
	}
}
