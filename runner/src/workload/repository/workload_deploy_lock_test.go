//go:build dbtest

package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/workload/model"
)

// holdingPlan は、plan を包み、ロックを持ったまま(plan の中で)止まる。entered を閉じて知らせ、release が閉じるまで待つ。
func holdingPlan(plan func(model.DeployState) (*model.DeployChange, error), entered, release chan struct{}) func(model.DeployState) (*model.DeployChange, error) {
	return func(state model.DeployState) (*model.DeployChange, error) {
		change, err := plan(state)
		close(entered)
		<-release
		return change, err
	}
}

// assertStillWaiting は、結果がまだ出ていない(ロックを待っている)ことを確かめる。
func assertStillWaiting(test *testing.T, results <-chan error, what string) {
	test.Helper()
	select {
	case err := <-results:
		test.Fatalf("%s: ロックが外れるまで待つはずが %v で終わりました", what, err)
	default:
	}
}

// TestWorkloadRepository_DeployConcurrentDifferent は、同時の2つのデプロイ(違う中身)が順番に処理され、
// 版が重複せず(2 と 3)、後の方が今の版になり、どちらの Spec も残ることを確かめる。
func TestWorkloadRepository_DeployConcurrentDifferent(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	entered, release := make(chan struct{}), make(chan struct{})
	first, second := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, holdingPlan(fixture.deployPlan(test, "first", nil), entered, release))
		first <- err
	}()
	<-entered
	go func() {
		_, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, fixture.deployPlan(test, "second", nil))
		second <- err
	}()
	waitForLockWait(test, fixture.db)
	assertStillWaiting(test, second, "2つ目のデプロイ")
	close(release)
	for _, results := range []chan error{first, second} {
		if err := resultOf(test, results); err != nil {
			test.Fatal(err)
		}
	}
	got, err := fixture.repo.Get(test.Context(), workload.ID())
	if err != nil || got.SpecVersion() != 3 || got.Record().Generation != 3 {
		test.Errorf("版 3、generation 3 のはずが %+v、%v でした", got.Record(), err)
	}
	if countRows(test, fixture.db, "specs", "workload_id = ?", workload.ID().String()) != 3 {
		test.Error("版 1、2、3 の 3 行のはずです(版が重複したか、失われました)")
	}
}

// TestWorkloadRepository_DeployConcurrentSame は、同時の2つのデプロイで、2つ目が、1つ目が書いた版を今の版として読むことを確かめる。
// 同じ中身なら、2つ目は新しい版を作らない(版が増えない)。ロックを取る前に読んでいると、古い版を読んで、同じ中身が2回できる。
func TestWorkloadRepository_DeployConcurrentSame(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	entered, release := make(chan struct{}), make(chan struct{})
	first, second := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, holdingPlan(fixture.deployPlan(test, "same", nil), entered, release))
		first <- err
	}()
	<-entered
	var seen model.DeployState
	go func() {
		_, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, func(state model.DeployState) (*model.DeployChange, error) {
			seen = state
			return nil, nil // 今の版と同じ中身だった、という判断
		})
		second <- err
	}()
	waitForLockWait(test, fixture.db)
	close(release)
	for _, results := range []chan error{first, second} {
		if err := resultOf(test, results); err != nil {
			test.Fatal(err)
		}
	}
	if seen.Current.Version != 2 || seen.LatestVersion != 2 || seen.Workload.SpecVersion() != 2 {
		test.Errorf("2つ目は、1つ目が書いた版 2 を今の版として読むはずが %d、%d、%d でした", seen.Current.Version, seen.LatestVersion, seen.Workload.SpecVersion())
	}
	if countRows(test, fixture.db, "specs", "workload_id = ?", workload.ID().String()) != 2 {
		test.Error("版 1 と 2 の 2 行のはずです")
	}
}

// TestWorkloadRepository_DeployAndScale は、デプロイ(ポートを無くす)の途中に来た台数の変更が待ち、
// どちらの変更も残ること、台数の変更の応答の internal_address が、デプロイ後の版(ポートなし)のものになることを確かめる。
// ロックと読み込みを1つの文にすると、ロックを待った後も、デプロイ前の版のポートの有無を読んでしまう。
func TestWorkloadRepository_DeployAndScale(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api") // 版 1 はポートあり
	entered, release := make(chan struct{}), make(chan struct{})
	deployResult := make(chan error, 1)
	scaled := make(chan model.Workload, 1)
	scaleResult := make(chan error, 1)
	go func() {
		_, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, holdingPlan(fixture.deployPlan(test, "v2", nil), entered, release))
		deployResult <- err
	}()
	<-entered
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
	if err := resultOf(test, deployResult); err != nil {
		test.Fatal(err)
	}
	if err := resultOf(test, scaleResult); err != nil {
		test.Fatal(err)
	}
	result := <-scaled
	if result.InternalAddress(rule.ClusterDomain{}) != nil || result.SpecVersion() != 2 || *result.Count() != 5 {
		test.Errorf("台数の変更の応答は、版 2(ポートなし)、台数 5 のはずが %+v でした", result.Record())
	}
	got, _ := fixture.repo.Get(test.Context(), workload.ID())
	if got.SpecVersion() != 2 || *got.Count() != 5 || got.Record().Generation != 3 {
		test.Errorf("版の切り替えも台数の変更も残るはずが %+v でした", got.Record())
	}
}

// TestWorkloadRepository_DeployAndDelete は、デプロイの途中に来た削除が待ち、削除の印も新しい版も残ることを確かめる。
func TestWorkloadRepository_DeployAndDelete(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	entered, release := make(chan struct{}), make(chan struct{})
	deployResult, deleteResult := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, holdingPlan(fixture.deployPlan(test, "v2", nil), entered, release))
		deployResult <- err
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
	for _, results := range []chan error{deployResult, deleteResult} {
		if err := resultOf(test, results); err != nil {
			test.Fatal(err)
		}
	}
	got, _ := fixture.repo.Get(test.Context(), workload.ID())
	if got.Status() != model.WorkloadDeleting || got.SpecVersion() != 2 {
		test.Errorf("削除中で版 2 のはずが %v、版 %d でした", got.Status(), got.SpecVersion())
	}
}

// TestWorkloadRepository_DeployAfterDelete は、削除が先に確定していたら、待っていたデプロイが ErrWorkloadDeleting で断られ、版が増えないことを確かめる。
func TestWorkloadRepository_DeployAfterDelete(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	entered, release := make(chan struct{}), make(chan struct{})
	deleteResult, deployResult := make(chan error, 1), make(chan error, 1)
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
		_, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, fixture.deployPlan(test, "v2", nil))
		deployResult <- err
	}()
	waitForLockWait(test, fixture.db)
	close(release)
	if err := resultOf(test, deleteResult); err != nil {
		test.Fatal(err)
	}
	if err := resultOf(test, deployResult); !isDeleting(err) {
		test.Errorf("削除が確定した後のデプロイは ErrWorkloadDeleting のはずが %v でした", err)
	}
	if countRows(test, fixture.db, "specs", "workload_id = ?", workload.ID().String()) != 1 {
		test.Error("断られたデプロイの版が残っています")
	}
}

// isDeleting は、エラーが削除中の Workload を断るものかを返す。
func isDeleting(err error) bool {
	return errors.Is(err, rule.ErrWorkloadDeleting)
}
