//go:build dbtest

package repository

import (
	"errors"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/tenant/model"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
)

// openTestDB は、使い捨ての DB に接続する。
func openTestDB(test *testing.T) *gorm.DB {
	test.Helper()
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	return db
}

// newTenant は、決めた時刻で Tenant を作る。
func newTenant(test *testing.T, name string, createdAt time.Time) model.Tenant {
	test.Helper()
	id, err := model.NewTenantID()
	if err != nil {
		test.Fatal(err)
	}
	tenantName, err := model.NewTenantName(name)
	if err != nil {
		test.Fatal(err)
	}
	quota := sharedmodel.Quota{CPUMillis: 2000, MemoryMiB: 4096, EphemeralStorageMiB: 10240, VolumeGiB: 50, Workloads: 10}
	return model.NewTenant(id, tenantName, quota, createdAt)
}

// TestTenantRepository_Create は、保存と読み出しを確かめる。
func TestTenantRepository_Create(test *testing.T) {
	db := openTestDB(test)
	repo := NewTenantRepository(db)
	tenant := newTenant(test, "org-1", time.Now())
	if err := repo.Create(test.Context(), tenant); err != nil {
		test.Fatal(err)
	}
	got, err := repo.Get(test.Context(), tenant.ID())
	if err != nil {
		test.Fatal(err)
	}
	if got.Record() != tenant.Record() {
		test.Errorf("保存した値と読んだ値が違います:\n%+v\n%+v", tenant.Record(), got.Record())
	}
	var namespace string
	if err := db.Raw("SELECT namespace FROM tenants WHERE id = ?", tenant.ID().String()).Scan(&namespace).Error; err != nil || namespace != "t-"+tenant.ID().String() {
		test.Errorf("namespace が t- + ID のはずが %q、%v でした", namespace, err)
	}
	if _, err := repo.Get(test.Context(), "00000000-0000-7000-8000-000000000000"); !errors.Is(err, rule.ErrTenantNotFound) {
		test.Errorf("無ければ ErrTenantNotFound のはずが %v でした", err)
	}
	if err := repo.Create(test.Context(), tenant); err == nil {
		test.Error("同じ ID は断るはずです")
	}
	// name が同じ Tenant を 2 つ作れる(表示用で、一意にしない)
	if err := repo.Create(test.Context(), newTenant(test, "org-1", time.Now())); err != nil {
		test.Errorf("同じ name でも作れるはずが %v でした", err)
	}
}

// TestTenantRepository_Update は、変更が runner の列だけを書き、watcher の列に触れないことを確かめる。
func TestTenantRepository_Update(test *testing.T) {
	db := openTestDB(test)
	repo := NewTenantRepository(db)
	tenant := newTenant(test, "org-1", time.Now())
	if err := repo.Create(test.Context(), tenant); err != nil {
		test.Fatal(err)
	}
	// watcher が状態を書いたことにする
	if err := db.Exec("UPDATE tenants SET status = 'ready', reason = '理由' WHERE id = ?", tenant.ID().String()).Error; err != nil {
		test.Fatal(err)
	}

	newName := "renamed"
	updated, err := repo.Update(test.Context(), tenant.ID(), func(target *model.Tenant) error {
		return target.Apply(model.TenantChange{Name: &newName}, time.Now())
	})
	if err != nil || updated.Name() != "renamed" {
		test.Fatalf("name が変わるはずが %v、%v でした", updated.Name(), err)
	}
	got, err := repo.Get(test.Context(), tenant.ID())
	if err != nil || got.Name() != "renamed" || got.Status() != model.TenantReady || got.Reason() == nil || *got.Reason() != "理由" {
		test.Errorf("name が変わり、status と reason が残るはずが %+v、%v でした", got.Record(), err)
	}
	if !got.Record().UpdatedAt.After(tenant.Record().UpdatedAt) {
		test.Error("updated_at が進むはずです")
	}
}

// TestTenantRepository_UpdateRollback は、変更が失敗したら何も保存されないことと、無い行の扱いを確かめる。
func TestTenantRepository_UpdateRollback(test *testing.T) {
	repo := NewTenantRepository(openTestDB(test))
	tenant := newTenant(test, "org-1", time.Now())
	if err := repo.Create(test.Context(), tenant); err != nil {
		test.Fatal(err)
	}
	boom := errors.New("変更の失敗")
	if _, err := repo.Update(test.Context(), tenant.ID(), func(*model.Tenant) error { return boom }); !errors.Is(err, boom) {
		test.Errorf("変更のエラーがそのまま返るはずが %v でした", err)
	}
	if _, err := repo.Update(test.Context(), "00000000-0000-7000-8000-000000000000", func(*model.Tenant) error { return nil }); !errors.Is(err, rule.ErrTenantNotFound) {
		test.Errorf("無ければ ErrTenantNotFound のはずが %v でした", err)
	}
	got, _ := repo.Get(test.Context(), tenant.ID())
	if got.Record() != tenant.Record() {
		test.Error("失敗した変更は保存されないはずです")
	}
}

// TestTenantRepository_Delete は、削除の受け付けが最初の時刻のまま残ることを確かめる。
func TestTenantRepository_Delete(test *testing.T) {
	repo := NewTenantRepository(openTestDB(test))
	tenant := newTenant(test, "org-1", time.Now())
	if err := repo.Create(test.Context(), tenant); err != nil {
		test.Fatal(err)
	}
	first := time.Now()
	remove := func(at time.Time) model.Tenant {
		updated, err := repo.Update(test.Context(), tenant.ID(), func(target *model.Tenant) error {
			target.RequestDelete(at)
			return nil
		})
		if err != nil {
			test.Fatal(err)
		}
		return updated
	}
	remove(first)
	again := remove(first.Add(time.Hour))
	if again.Status() != model.TenantDeleting || again.Record().DeleteRequestedAt.UnixMicro() != first.UnixMicro() {
		test.Errorf("最初の時刻が残るはずが %v でした", again.Record().DeleteRequestedAt)
	}
}

// TestTenantRepository_List は、作った順に並び、cursor で重複も抜けもなく最後まで読めることを確かめる。
func TestTenantRepository_List(test *testing.T) {
	repo := NewTenantRepository(openTestDB(test))
	base := time.Now().Add(-time.Hour)
	var created []model.Tenant
	// 5 件のうち、3 件は作った時刻が同じ(id で順番が決まる)
	for _, at := range []time.Time{base, base.Add(time.Second), base.Add(time.Second), base.Add(time.Second), base.Add(2 * time.Second)} {
		tenant := newTenant(test, "org", at)
		if err := repo.Create(test.Context(), tenant); err != nil {
			test.Fatal(err)
		}
		created = append(created, tenant)
	}

	var read []sharedmodel.TenantID
	var after *model.TenantCursor
	for range 10 {
		page, err := repo.List(test.Context(), after, 2)
		if err != nil {
			test.Fatal(err)
		}
		for _, tenant := range page {
			read = append(read, tenant.ID())
		}
		if len(page) < 2 {
			break
		}
		cursor := page[len(page)-1].Cursor()
		after = &cursor
	}
	if len(read) != len(created) {
		test.Fatalf("5 件を重複も抜けもなく読むはずが %d 件でした", len(read))
	}
	for index, tenant := range created {
		if read[index] != tenant.ID() {
			test.Errorf("%d 番目が作った順になるはずが %s でした", index, read[index])
		}
	}
}

// waitForLockWaiter は、行のロックを待っている接続が現れるのを待つ。
// 時間で待つ代わりに、PostgreSQL に「ロックを待っている接続がある」ことを尋ねて、確かな順番を作る。
func waitForLockWaiter(test *testing.T, db *gorm.DB) {
	test.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var waiting int
		if err := db.Raw("SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()").Scan(&waiting).Error; err != nil {
			test.Fatal(err)
		}
		if waiting > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	test.Fatal("2 つ目の変更が、ロックを待つ状態になりませんでした(FOR UPDATE が効いていません)")
}

// TestTenantRepository_ConcurrentUpdate は、同時の変更が行ロックで順番に処理され、片方の更新が消えないことを確かめる。
// 1 つ目がロックを持ったまま止まり、2 つ目がロックを待つのを確かめてから、1 つ目を進める。
func TestTenantRepository_ConcurrentUpdate(test *testing.T) {
	db := openTestDB(test)
	repo := NewTenantRepository(db)
	tenant := newTenant(test, "org-1", time.Now())
	if err := repo.Create(test.Context(), tenant); err != nil {
		test.Fatal(err)
	}
	cpu, memory := 111, 222
	locked, release := make(chan struct{}), make(chan struct{})
	var group sync.WaitGroup
	run := func(change model.TenantChange, hold bool) {
		defer group.Done()
		_, err := repo.Update(test.Context(), tenant.ID(), func(target *model.Tenant) error {
			if hold {
				close(locked)
				<-release
			}
			return target.Apply(change, time.Now())
		})
		if err != nil {
			test.Error(err)
		}
	}
	group.Add(2)
	go run(model.TenantChange{Quota: model.QuotaInput{CPUMillis: &cpu}}, true)
	<-locked
	go run(model.TenantChange{Quota: model.QuotaInput{MemoryMiB: &memory}}, false)
	waitForLockWaiter(test, db)
	close(release)
	group.Wait()
	got, err := repo.Get(test.Context(), tenant.ID())
	if err != nil || got.Quota().CPUMillis != 111 || got.Quota().MemoryMiB != 222 {
		test.Errorf("2 つの変更が両方残るはずが %+v、%v でした", got.Quota(), err)
	}
}
