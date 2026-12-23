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

// rollbackTo は、指定した版へ巻き戻す Rollback の呼び出しを返す。hold が nil でなければ、ロックを持ったまま entered を閉じ、release を待つ。
func (fixture *workloadFixture) rollbackTo(test *testing.T, id sharedmodel.WorkloadID, version int, hold func()) (model.Workload, error) {
	test.Helper()
	return fixture.repo.Rollback(test.Context(), id, version, func(target *model.Workload, spec *model.SpecRecord) error {
		if hold != nil {
			hold()
		}
		return target.Rollback(version, spec, time.Now())
	})
}

// deployedTwice は、版 2(ポートなし)まで進めた Workload を返す(巻き戻しの先に版 1 がある状態)。
func (fixture *workloadFixture) deployedTwice(test *testing.T) model.Workload {
	test.Helper()
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api") // 版 1 はポートあり
	if _, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, fixture.deployPlan(test, "v2", nil)); err != nil {
		test.Fatal(err)
	}
	return workload
}

// TestWorkloadRepository_RollbackDuringDeploy は、デプロイの途中に来た巻き戻しがロックを待ち、デプロイの後の状態を読んで、
// 版 3 を作ったうえで版 1 に戻ることを確かめる(ロックを外すと、古い状態を読んで版が混ざる)。
func TestWorkloadRepository_RollbackDuringDeploy(test *testing.T) {
	fixture := newWorkloadFixture(test)
	workload := fixture.deployedTwice(test)
	entered, release := make(chan struct{}), make(chan struct{})
	deployResult, rollbackResult := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, holdingPlan(fixture.deployPlan(test, "v3", nil), entered, release))
		deployResult <- err
	}()
	<-entered
	rolled := make(chan model.Workload, 1)
	go func() {
		result, err := fixture.rollbackTo(test, workload.ID(), 1, nil)
		rolled <- result
		rollbackResult <- err
	}()
	waitForLockWait(test, fixture.db)
	assertStillWaiting(test, rollbackResult, "巻き戻し")
	close(release)
	for _, results := range []chan error{deployResult, rollbackResult} {
		if err := resultOf(test, results); err != nil {
			test.Fatal(err)
		}
	}
	got, err := fixture.repo.Get(test.Context(), workload.ID())
	if err != nil || got.SpecVersion() != 1 || got.Record().Generation != 4 || got.InternalAddress(rule.ClusterDomain{}) == nil {
		test.Errorf("デプロイ(版 3)の後に版 1 へ戻り、generation 4 のはずが %+v、%v でした", got.Record(), err)
	}
	if result := <-rolled; result.Record().Generation != 4 {
		test.Errorf("巻き戻しの応答は、デプロイの後(generation 4)のはずが %d でした", result.Record().Generation)
	}
	if countRows(test, fixture.db, "specs", "workload_id = ?", workload.ID().String()) != 3 {
		test.Error("版 1、2、3 が残るはずです")
	}
}

// TestWorkloadRepository_ScaleDuringRollback は、巻き戻しの途中に来た台数の変更が待ち、どちらも残ることを確かめる。
func TestWorkloadRepository_ScaleDuringRollback(test *testing.T) {
	fixture := newWorkloadFixture(test)
	workload := fixture.deployedTwice(test)
	entered, release := make(chan struct{}), make(chan struct{})
	rollbackResult, scaleResult := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := fixture.rollbackTo(test, workload.ID(), 1, func() { close(entered); <-release })
		rollbackResult <- err
	}()
	<-entered
	scaled := make(chan model.Workload, 1)
	go func() {
		result, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error {
			return target.Scale(model.Count(5), time.Now())
		})
		scaled <- result
		scaleResult <- err
	}()
	waitForLockWait(test, fixture.db)
	assertStillWaiting(test, scaleResult, "台数の変更")
	close(release)
	for _, results := range []chan error{rollbackResult, scaleResult} {
		if err := resultOf(test, results); err != nil {
			test.Fatal(err)
		}
	}
	if result := <-scaled; result.SpecVersion() != 1 || result.InternalAddress(rule.ClusterDomain{}) == nil || *result.Count() != 5 {
		test.Errorf("台数の変更の応答は、巻き戻した後の版 1(ポートあり)、台数 5 のはずが %+v でした", result.Record())
	}
	got, _ := fixture.repo.Get(test.Context(), workload.ID())
	if got.SpecVersion() != 1 || *got.Count() != 5 || got.Record().Generation != 4 {
		test.Errorf("巻き戻しも台数の変更も残るはずが %+v でした", got.Record())
	}
}

// TestWorkloadRepository_DeleteDuringRollback は、巻き戻しの途中に来た削除が待ち、削除の印と戻した版が残ることを確かめる。
func TestWorkloadRepository_DeleteDuringRollback(test *testing.T) {
	fixture := newWorkloadFixture(test)
	workload := fixture.deployedTwice(test)
	entered, release := make(chan struct{}), make(chan struct{})
	rollbackResult, deleteResult := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := fixture.rollbackTo(test, workload.ID(), 1, func() { close(entered); <-release })
		rollbackResult <- err
	}()
	<-entered
	go func() {
		_, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error {
			target.RequestDelete(time.Now())
			return nil
		})
		deleteResult <- err
	}()
	waitForLockWait(test, fixture.db)
	assertStillWaiting(test, deleteResult, "削除")
	close(release)
	for _, results := range []chan error{rollbackResult, deleteResult} {
		if err := resultOf(test, results); err != nil {
			test.Fatal(err)
		}
	}
	got, _ := fixture.repo.Get(test.Context(), workload.ID())
	if got.Status() != model.WorkloadDeleting || got.SpecVersion() != 1 {
		test.Errorf("削除中で版 1 のはずが %v、版 %d でした", got.Status(), got.SpecVersion())
	}
}

// TestWorkloadRepository_RollbackAfterDelete は、削除が先に確定していたら、待っていた巻き戻しが断られ、版が動かないことを確かめる。
func TestWorkloadRepository_RollbackAfterDelete(test *testing.T) {
	fixture := newWorkloadFixture(test)
	workload := fixture.deployedTwice(test)
	entered, release := make(chan struct{}), make(chan struct{})
	deleteResult, rollbackResult := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error {
			target.RequestDelete(time.Now())
			close(entered)
			<-release
			return nil
		})
		deleteResult <- err
	}()
	<-entered
	go func() {
		_, err := fixture.rollbackTo(test, workload.ID(), 1, nil)
		rollbackResult <- err
	}()
	waitForLockWait(test, fixture.db)
	close(release)
	if err := resultOf(test, deleteResult); err != nil {
		test.Fatal(err)
	}
	if err := resultOf(test, rollbackResult); !errors.Is(err, rule.ErrWorkloadDeleting) {
		test.Errorf("削除が確定した後の巻き戻しは ErrWorkloadDeleting のはずが %v でした", err)
	}
	if got, _ := fixture.repo.Get(test.Context(), workload.ID()); got.SpecVersion() != 2 {
		test.Errorf("版は 2 のままのはずが %d でした", got.SpecVersion())
	}
}

// TestWorkloadRepository_RollbackRefusals は、削除中の Workload と、削除中の Tenant の中の Workload への巻き戻しが、
// 版が動かないまま断られることを確かめる。
func TestWorkloadRepository_RollbackRefusals(test *testing.T) {
	fixture := newWorkloadFixture(test)
	workload := fixture.deployedTwice(test)
	other := fixture.create(test, workload.Record().TenantID, "other")
	test.Run("削除中の Workload", func(test *testing.T) {
		if _, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error {
			target.RequestDelete(time.Now())
			return nil
		}); err != nil {
			test.Fatal(err)
		}
		if _, err := fixture.rollbackTo(test, workload.ID(), 1, nil); !errors.Is(err, rule.ErrWorkloadDeleting) {
			test.Errorf("ErrWorkloadDeleting のはずが %v でした", err)
		}
		if got, _ := fixture.repo.Get(test.Context(), workload.ID()); got.SpecVersion() != 2 {
			test.Errorf("版は 2 のままのはずが %d でした", got.SpecVersion())
		}
	})
	test.Run("削除中の Tenant の中の Workload", func(test *testing.T) {
		if err := fixture.db.Exec("UPDATE tenants SET delete_requested_at = now() WHERE id = ?", workload.Record().TenantID.String()).Error; err != nil {
			test.Fatal(err)
		}
		if _, err := fixture.repo.Deploy(test.Context(), other.ID(), nil, fixture.deployPlan(test, "x", nil)); !errors.Is(err, rule.ErrTenantDeleting) {
			test.Fatalf("前提: Deploy も ErrTenantDeleting のはずが %v でした", err)
		}
		if _, err := fixture.rollbackTo(test, other.ID(), 1, nil); !errors.Is(err, rule.ErrTenantDeleting) {
			test.Errorf("ErrTenantDeleting のはずが %v でした", err)
		}
	})
}
