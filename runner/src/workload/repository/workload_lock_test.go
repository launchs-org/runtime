//go:build dbtest

package repository

import (
	"errors"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/workload/model"
)

// waitForLockWait は、別の接続がロックを待っている状態になるまで待つ。待たなければ、時間切れでテストを失敗にする。
// ロックが効いていれば、後から来た操作は待つ。効いていなければ待たずに進んでしまい、この確認が時間切れになる。
func waitForLockWait(test *testing.T, db *gorm.DB) {
	test.Helper()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		var waiting int64
		err := db.Raw("SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting).Error
		if err != nil {
			test.Fatalf("pg_stat_activity を読めません: %v", err)
		}
		if waiting > 0 {
			return
		}
		select {
		case <-deadline.C:
			test.Fatal("ロックを待つ接続が現れませんでした(ロックが効いていません)")
		case <-ticker.C:
		}
	}
}

// resultOf は、別の goroutine の結果を、決めた時間だけ待って受け取る。
func resultOf(test *testing.T, results <-chan error) error {
	test.Helper()
	select {
	case err := <-results:
		return err
	case <-time.After(10 * time.Second):
		test.Fatal("処理が終わりません")
		return nil
	}
}

// TestWorkloadRepository_ScaleAndDeleteSerialized は、台数の変更の途中(Workload の行をロックしている間)に来た削除が、
// 変更が終わるまで待ち、削除も台数の変更も失われないことを確かめる。
// ロックが無いと、削除が古い行を読んで書き、台数の変更か削除の印のどちらかが消える。
func TestWorkloadRepository_ScaleAndDeleteSerialized(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")

	entered, release := make(chan struct{}), make(chan struct{})
	scaleResult, deleteResult := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error {
			if err := target.Scale(model.Count(5), time.Now()); err != nil {
				return err
			}
			close(entered) // ロックを持ったまま、ここで止まる
			<-release
			return nil
		})
		scaleResult <- err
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
	select {
	case err := <-deleteResult:
		test.Fatalf("台数の変更が終わるまで、削除は待つはずが %v で終わりました", err)
	default:
	}
	close(release)
	if err := resultOf(test, scaleResult); err != nil {
		test.Fatal(err)
	}
	if err := resultOf(test, deleteResult); err != nil {
		test.Fatal(err)
	}
	got, err := fixture.repo.Get(test.Context(), workload.ID())
	if err != nil {
		test.Fatal(err)
	}
	if got.Status() != model.WorkloadDeleting || got.Record().DeleteRequestedAt == nil || *got.Count() != 5 || got.Record().Generation != 2 {
		test.Errorf("削除と台数の変更の両方が残るはずが %v、台数 %d、generation %d でした", got.Status(), *got.Count(), got.Record().Generation)
	}
}

// TestWorkloadRepository_ScaleWaitsForTenantDelete は、Tenant の削除の受け付けの途中(Tenant を FOR UPDATE でロックしている間)に
// 来た台数の変更が待ち、削除が確定した後に ErrTenantDeleting で断られることを確かめる。
// Tenant をロックしなければ、削除前の状態を読んで、削除中の Tenant の中を変えてしまう。
func TestWorkloadRepository_ScaleWaitsForTenantDelete(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")

	holder := fixture.db.Begin()
	if err := holder.Error; err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() { holder.Rollback() })
	var locked struct{ ID string }
	if err := holder.Table("tenants").Select("id").Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).Where("id = ?", tenant.ID().String()).Take(&locked).Error; err != nil {
		test.Fatal(err)
	}
	if err := holder.Exec("UPDATE tenants SET delete_requested_at = now() WHERE id = ?", tenant.ID().String()).Error; err != nil {
		test.Fatal(err)
	}

	result := make(chan error, 1)
	go func() {
		_, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error {
			return target.Scale(model.Count(5), time.Now())
		})
		result <- err
	}()
	waitForLockWait(test, fixture.db)
	select {
	case err := <-result:
		test.Fatalf("Tenant の削除が確定するまで、台数の変更は待つはずが %v で終わりました", err)
	default:
	}
	if err := holder.Commit().Error; err != nil {
		test.Fatal(err)
	}
	if err := resultOf(test, result); !errors.Is(err, rule.ErrTenantDeleting) {
		test.Errorf("削除が確定した後は ErrTenantDeleting のはずが %v でした", err)
	}
	got, _ := fixture.repo.Get(test.Context(), workload.ID())
	if *got.Count() != 2 {
		test.Errorf("断られた変更は保存されないはずが台数 %d でした", *got.Count())
	}
}

// TestWorkloadRepository_CreateWaitsForTenantLock は、Tenant が FOR SHARE でロックされている間(Workload の変更の途中など)、
// Workload の作成が待つことを確かめる。作成が Tenant を FOR UPDATE でロックするので、数の確認と書き込みの間に、他の変更が入らない。
func TestWorkloadRepository_CreateWaitsForTenantLock(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)

	holder := fixture.db.Begin()
	if err := holder.Error; err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() { holder.Rollback() })
	var locked struct{ ID string }
	if err := holder.Table("tenants").Select("id").Clauses(clause.Locking{Strength: clause.LockingStrengthShare}).Where("id = ?", tenant.ID().String()).Take(&locked).Error; err != nil {
		test.Fatal(err)
	}

	workload, spec := fixture.build(test, tenant.ID(), "api", time.Now())
	result := make(chan error, 1)
	go func() { result <- fixture.repo.Create(test.Context(), workload, spec) }()
	waitForLockWait(test, fixture.db)
	select {
	case err := <-result:
		test.Fatalf("Tenant のロックが外れるまで、作成は待つはずが %v で終わりました", err)
	default:
	}
	if err := holder.Commit().Error; err != nil {
		test.Fatal(err)
	}
	if err := resultOf(test, result); err != nil {
		test.Errorf("ロックが外れたら作れるはずが %v でした", err)
	}
}

// TestWorkloadRepository_ConcurrentScales は、同じ Workload への同時の台数の変更が、順番に処理され、
// generation が変更の回数だけ増えることを確かめる(読んでから書くまでに、他の変更が入らない)。
func TestWorkloadRepository_ConcurrentScales(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	const changes = 8
	var group sync.WaitGroup
	for index := range changes {
		group.Add(1)
		go func() {
			defer group.Done()
			// 台数は元の 2 と重ならない 10 以上にして、どの変更も、台数が変わる変更にする
			if _, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error {
				return target.Scale(model.Count(10+index), time.Now())
			}); err != nil {
				test.Error(err)
			}
		}()
	}
	group.Wait()
	got, err := fixture.repo.Get(test.Context(), workload.ID())
	if err != nil {
		test.Fatal(err)
	}
	if got.Record().Generation != 1+changes {
		test.Errorf("generation は 1 + %d のはずが %d でした", changes, got.Record().Generation)
	}
}
