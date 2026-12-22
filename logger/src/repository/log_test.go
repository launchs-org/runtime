//go:build dbtest

package repository

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/logger/model"
	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/shared/database"
)

const (
	tenantA   = "0192f3a0-0000-7000-8000-00000000000a"
	tenantB   = "0192f3a0-0000-7000-8000-00000000000b"
	workloadA = "0192f3a0-0000-7000-8000-0000000000a1"
	workloadB = "0192f3a0-0000-7000-8000-0000000000b1"
)

// day は、2026-12-22 から offset 日ずれた日を返す。
func day(offset int) model.Day {
	return model.NewDay(time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)).AddDays(offset)
}

// entry は、日 dayOffset の正午の、tenant と workload のログ1行を返す。
func entry(tenant, workload string, dayOffset int, message string) model.Entry {
	return model.Entry{
		Time: day(dayOffset).Start().Add(12 * time.Hour), TenantID: tenant, WorkloadID: workload,
		Instance: "pod-1", SpecVersion: 1, Stream: "stdout", Message: message,
	}
}

// openRepository は、使い捨ての DB に接続し、ログの repository を作る。lockTimeout は短くする。
func openRepository(test *testing.T) (*LogRepository, *gorm.DB) {
	test.Helper()
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() { _ = sqlDB.Close() })
	return NewLogRepository(db, 300*time.Millisecond), db
}

// countRows は、logs の行の数を返す(条件つき)。
func countRows(test *testing.T, db *gorm.DB, where string, args ...any) int64 {
	test.Helper()
	var count int64
	if err := db.Table("logs").Where(where, args...).Count(&count).Error; err != nil {
		test.Fatal(err)
	}
	return count
}

// TestLogRepository_InsertMissingPartition は、パーティションが無い日の行は ErrPartitionMissing で、何も入らないことを確かめる。
func TestLogRepository_InsertMissingPartition(test *testing.T) {
	repo, db := openRepository(test)
	if err := repo.EnsurePartitions(test.Context(), []model.Day{day(0)}); err != nil {
		test.Fatal(err)
	}
	// 今日の行と、パーティションの無い明日の行を一緒に書く
	err := repo.Insert(test.Context(), []model.Entry{entry(tenantA, workloadA, 0, "today"), entry(tenantA, workloadA, 1, "tomorrow")})
	if !errors.Is(err, model.ErrPartitionMissing) {
		test.Fatalf("ErrPartitionMissing のはずが %v でした", err)
	}
	if count := countRows(test, db, "true"); count != 0 {
		test.Errorf("全部入らないはずが %d 行入りました", count)
	}
}

// TestLogRepository_Insert は、作ったパーティションに、列の値がそのまま入り、xid と id が DB で決まることを確かめる。
func TestLogRepository_Insert(test *testing.T) {
	repo, db := openRepository(test)
	if err := repo.EnsurePartitions(test.Context(), []model.Day{day(0)}); err != nil {
		test.Fatal(err)
	}
	logged := entry(tenantA, workloadA, 0, "こんにちは")
	logged.Stream, logged.SpecVersion, logged.Instance = "stderr", 7, "api-1"
	logged.Time = logged.Time.Add(123456 * time.Microsecond)
	if err := repo.Insert(test.Context(), []model.Entry{logged, entry(tenantA, workloadA, 0, "二行目")}); err != nil {
		test.Fatal(err)
	}
	var row struct {
		ID          int64
		Time        time.Time
		Xid         string
		TenantID    string
		WorkloadID  string
		Instance    string
		SpecVersion int
		Stream      string
		Message     string
	}
	if err := db.Raw("SELECT id, time, xid::text AS xid, tenant_id, workload_id, instance, spec_version, stream, message FROM logs WHERE message = ?", "こんにちは").Scan(&row).Error; err != nil {
		test.Fatal(err)
	}
	if !row.Time.Equal(logged.Time) || row.TenantID != tenantA || row.WorkloadID != workloadA || row.Instance != "api-1" ||
		row.SpecVersion != 7 || row.Stream != "stderr" || row.ID == 0 || row.Xid == "" {
		test.Errorf("保存した値が違います: %+v", row)
	}
	var sameTransaction int64
	if err := db.Raw("SELECT count(DISTINCT xid) FROM logs").Scan(&sameTransaction).Error; err != nil || sameTransaction != 1 {
		test.Errorf("1 回の書き込みは 1 つのトランザクション(xid が 1 種類)のはずが %d 種類でした(%v)", sameTransaction, err)
	}
}

// TestLogRepository_InsertIsOneTransaction は、まとめて書く途中(別の INSERT 文)で失敗したら、先に書いた分も入らないことと、
// 失敗が「パーティションが無い」ことと取り違えられないことを確かめる。
func TestLogRepository_InsertIsOneTransaction(test *testing.T) {
	repo, db := openRepository(test)
	if err := repo.EnsurePartitions(test.Context(), []model.Day{day(0)}); err != nil {
		test.Fatal(err)
	}
	entries := make([]model.Entry, 0, insertBatchSize+10)
	for index := 0; index < insertBatchSize+9; index++ {
		entries = append(entries, entry(tenantA, workloadA, 0, fmt.Sprintf("line %d", index)))
	}
	// 2 つ目の INSERT 文に入る最後の行だけ、stream の CHECK に反する
	bad := entry(tenantA, workloadA, 0, "bad")
	bad.Stream = "bogus"
	entries = append(entries, bad)

	err := repo.Insert(test.Context(), entries)
	if err == nil || errors.Is(err, model.ErrPartitionMissing) {
		test.Fatalf("CHECK の違反が、パーティションの不足とは別のエラーで返るはずが %v でした", err)
	}
	if count := countRows(test, db, "true"); count != 0 {
		test.Errorf("1 つのトランザクションなので、1 行も入らないはずが %d 行入りました", count)
	}

	// 不正な行を除けば、同じ数の行が 2 つの INSERT 文に分かれて、全部入る
	if err := repo.Insert(test.Context(), entries[:len(entries)-1]); err != nil {
		test.Fatal(err)
	}
	if count := countRows(test, db, "true"); count != insertBatchSize+9 {
		test.Errorf("%d 行入るはずが %d 行でした", insertBatchSize+9, count)
	}
}

// TestLogRepository_EnsurePartitionsConcurrent は、複数の logger が同じ日の子の表を同時に作っても、どれも失敗しないことを確かめる。
func TestLogRepository_EnsurePartitionsConcurrent(test *testing.T) {
	repo, _ := openRepository(test)
	const callers = 8
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- repo.EnsurePartitions(test.Context(), []model.Day{day(0), day(1), day(2)})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			test.Errorf("同時に作って失敗しました: %v", err)
		}
	}
	days, err := repo.ListPartitions(test.Context())
	if err != nil || len(days) != 3 {
		test.Fatalf("子の表は 3 つのはずが %v、%v でした", days, err)
	}
}

// TestLogRepository_ListPartitions は、日の形の名前の子の表だけを返すことを確かめる(手で作った別の名前は、捨てる対象にしない)。
func TestLogRepository_ListPartitions(test *testing.T) {
	repo, db := openRepository(test)
	if err := repo.EnsurePartitions(test.Context(), []model.Day{day(0), day(-3)}); err != nil {
		test.Fatal(err)
	}
	err := db.Exec("CREATE TABLE logs_manual PARTITION OF logs FOR VALUES FROM ('2020-01-01 00:00:00+00') TO ('2020-01-02 00:00:00+00')").Error
	if err != nil {
		test.Fatal(err)
	}
	days, err := repo.ListPartitions(test.Context())
	if err != nil {
		test.Fatal(err)
	}
	if len(days) != 2 || days[0].Name() != day(-3).Name() || days[1].Name() != day(0).Name() {
		test.Errorf("日の形の 2 つだけのはずが %v でした", days)
	}
}

// TestLogRepository_DropPartition は、指定した日の行だけが消え、ほかの日の行は残ることを確かめる。
func TestLogRepository_DropPartition(test *testing.T) {
	repo, db := openRepository(test)
	if err := repo.EnsurePartitions(test.Context(), []model.Day{day(-9), day(-8), day(0)}); err != nil {
		test.Fatal(err)
	}
	entries := []model.Entry{entry(tenantA, workloadA, -9, "old"), entry(tenantA, workloadA, -8, "old2"), entry(tenantA, workloadA, 0, "today")}
	if err := repo.Insert(test.Context(), entries); err != nil {
		test.Fatal(err)
	}
	dropped, err := repo.DropPartition(test.Context(), day(-9))
	if err != nil || !dropped {
		test.Fatalf("捨てられるはずが %v、%v でした", dropped, err)
	}
	if countRows(test, db, "message = 'old'") != 0 || countRows(test, db, "message = 'old2'") != 1 || countRows(test, db, "message = 'today'") != 1 {
		test.Error("指定した日の行だけが消えるはずです")
	}
	// もう無い日を捨てても、エラーにしない
	if dropped, err := repo.DropPartition(test.Context(), day(-9)); err != nil || !dropped {
		test.Errorf("無い日を捨てても成功のはずが %v、%v でした", dropped, err)
	}
}

// TestLogRepository_DropPartitionLockTimeout は、ほかがロックを持っていて待ちきれないとき、待ち続けずに false を返し、
// 親の表への書き込みを止めないことを確かめる。
func TestLogRepository_DropPartitionLockTimeout(test *testing.T) {
	repo, db := openRepository(test)
	if err := repo.EnsurePartitions(test.Context(), []model.Day{day(-9), day(0)}); err != nil {
		test.Fatal(err)
	}
	// 別の接続が、捨てる日の子の表を読んだまま、トランザクションを閉じない
	holder := db.Begin()
	test.Cleanup(func() { holder.Rollback() })
	if err := holder.Exec("LOCK TABLE " + day(-9).Name() + " IN ACCESS SHARE MODE").Error; err != nil {
		test.Fatal(err)
	}

	started := time.Now()
	dropped, err := repo.DropPartition(test.Context(), day(-9))
	if err != nil || dropped {
		test.Fatalf("取れなければ false、エラー無しのはずが %v、%v でした", dropped, err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		test.Errorf("待ち続けています(%v)", elapsed)
	}
	holder.Rollback()
	if dropped, err := repo.DropPartition(test.Context(), day(-9)); err != nil || !dropped {
		test.Errorf("ロックが外れたら捨てられるはずが %v、%v でした", dropped, err)
	}
}

// insertTenant は、runner が書いたのと同じ形の Tenant の行を入れる。
func insertTenant(test *testing.T, db *gorm.DB, id string) {
	test.Helper()
	err := db.Exec(`INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib,
		quota_volume_gib, quota_workloads, created_at, updated_at)
		VALUES (?, 'org', ?, 1, 2, 3, 4, 5, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`, id, "t-"+id).Error
	if err != nil {
		test.Fatal(err)
	}
}

// TestLogRepository_DeleteOrphanedTenantLogs は、tenants に無い Tenant のログだけが、小さく分けて消えることを確かめる。
func TestLogRepository_DeleteOrphanedTenantLogs(test *testing.T) {
	repo, db := openRepository(test)
	insertTenant(test, db, tenantA)
	if err := repo.EnsurePartitions(test.Context(), []model.Day{day(0), day(-1)}); err != nil {
		test.Fatal(err)
	}
	entries := []model.Entry{
		entry(tenantA, workloadA, 0, "keep-1"), entry(tenantA, workloadA, -1, "keep-2"),
		entry(tenantB, workloadB, 0, "gone-1"), entry(tenantB, workloadB, 0, "gone-2"), entry(tenantB, workloadB, -1, "gone-3"),
	}
	if err := repo.Insert(test.Context(), entries); err != nil {
		test.Fatal(err)
	}

	deleted, err := repo.DeleteOrphanedTenantLogs(test.Context(), 2)
	if err != nil || deleted != 2 {
		test.Fatalf("上限の 2 行が消えるはずが %d、%v でした", deleted, err)
	}
	deleted, err = repo.DeleteOrphanedTenantLogs(test.Context(), 2)
	if err != nil || deleted != 1 {
		test.Fatalf("残りの 1 行が消えるはずが %d、%v でした", deleted, err)
	}
	if countRows(test, db, "tenant_id = ?", tenantB) != 0 || countRows(test, db, "tenant_id = ?", tenantA) != 2 {
		test.Error("消えた Tenant のログだけが消え、残っている Tenant のログは残るはずです")
	}
	if deleted, err := repo.DeleteOrphanedTenantLogs(test.Context(), 2); err != nil || deleted != 0 {
		test.Errorf("もう消すものが無いはずが %d、%v でした", deleted, err)
	}
}
