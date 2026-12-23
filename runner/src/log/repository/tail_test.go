//go:build dbtest

package repository

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/log/model"
)

// insertXid は、tx の中で行を入れる。
func insertXid(test *testing.T, tx *gorm.DB, second int, message string) {
	test.Helper()
	insertLog(test, tx, logTenant, logWorkload, second, "pod", "stdout", message)
}

// waitSettled は、今までに書いた行が、追尾で読めるようになるまで待つ。
// 読めるかは、同じ PostgreSQL の、ほかのデータベース(並べて動いているテスト)で動いているトランザクションにもよるため。
func waitSettled(test *testing.T, db *gorm.DB) {
	test.Helper()
	var written string
	if err := db.Raw("SELECT pg_current_xact_id()::text").Scan(&written).Error; err != nil {
		test.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		var settled bool
		if err := db.Raw("SELECT pg_snapshot_xmin(pg_current_snapshot()) > ?::xid8", written).Scan(&settled).Error; err != nil {
			test.Fatal(err)
		}
		if settled {
			return
		}
		if time.Now().After(deadline) {
			test.Fatal("ほかのトランザクションが終わりません")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestLogTailRepository_ReadAfterInCommitOrder は、id の順とコミットの順が逆でも、抜けも重複も無いことを確かめる。
func TestLogTailRepository_ReadAfterInCommitOrder(test *testing.T) {
	db := openLogDB(test)
	repo := NewLogTailRepository(db)
	query := model.LogQuery{TenantID: logTenant, WorkloadID: logWorkload}

	horizon, err := repo.Horizon(test.Context())
	if err != nil {
		test.Fatal(err)
	}
	position := model.LogPosition{Xid: horizon}
	read := func() []string {
		batch, err := repo.ReadAfter(test.Context(), query, position)
		if err != nil {
			test.Fatal(err)
		}
		if len(batch.Entries) > 0 {
			last := batch.Entries[len(batch.Entries)-1]
			position = model.LogPosition{Xid: last.Xid, ID: last.ID}
		}
		if next := (model.LogPosition{Xid: batch.Horizon}); !batch.Full && next.After(position) {
			position = next
		}
		return messages(batch.Entries)
	}

	// 先に始めた(番号の小さい)トランザクションが、後からコミットする
	first := db.Begin()
	insertXid(test, first, 1, "first")
	second := db.Begin()
	insertXid(test, second, 2, "second")
	if err := second.Commit().Error; err != nil {
		test.Fatal(err)
	}
	if got := read(); len(got) != 0 {
		test.Fatalf("前のトランザクションが動いている間は、何も返さないはずが %v でした", got)
	}
	if err := first.Commit().Error; err != nil {
		test.Fatal(err)
	}
	waitSettled(test, db)
	if got := read(); !slices.Equal(got, []string{"first", "second"}) {
		test.Fatalf("両方が順に返るはずが %v でした", got)
	}
	if got := read(); len(got) != 0 {
		test.Errorf("同じ行は2回返さないはずが %v でした", got)
	}
}

// TestLogTailRepository_ReadAfter は、絞り込み、行の有無、上限、Workload の有無を確かめる。
func TestLogTailRepository_ReadAfter(test *testing.T) {
	db := openLogDB(test)
	repo := NewLogTailRepository(db)
	for second := range 1001 {
		insertLog(test, db, logTenant, logWorkload, second, "pod-a", "stdout", fmt.Sprint(second))
	}
	insertLog(test, db, logTenant, logWorkload, 2000, "pod-b", "stderr", "err")
	insertLog(test, db, logOtherTenant, logWorkload, 2000, "pod-b", "stderr", "other-tenant")
	waitSettled(test, db)
	query := model.LogQuery{TenantID: logTenant, WorkloadID: logWorkload}

	batch, err := repo.ReadAfter(test.Context(), query, model.LogPosition{})
	if err != nil || len(batch.Entries) != 1000 || !batch.Full || batch.Alive {
		test.Fatalf("1000 行で残りあり、Workload は無いはずが %d 行、%v、%v、%v でした", len(batch.Entries), batch.Full, batch.Alive, err)
	}
	last := batch.Entries[len(batch.Entries)-1]
	batch, err = repo.ReadAfter(test.Context(), query, model.LogPosition{Xid: last.Xid, ID: last.ID})
	if err != nil || !slices.Equal(messages(batch.Entries), []string{"1000", "err"}) || batch.Full {
		test.Fatalf("残りの 2 行のはずが %v、%v でした", messages(batch.Entries), err)
	}

	since := logBase.Add(1500 * 1e9)
	query.Since, query.Instance, query.Stream = &since, "pod-b", model.LogStderr
	batch, err = repo.ReadAfter(test.Context(), query, model.LogPosition{})
	if err != nil || !slices.Equal(messages(batch.Entries), []string{"err"}) {
		test.Errorf("絞り込んで err だけのはずが %v、%v でした", messages(batch.Entries), err)
	}
	query.Instance = "none"
	batch, err = repo.ReadAfter(test.Context(), query, model.LogPosition{})
	if err != nil || len(batch.Entries) != 0 || batch.Full || batch.Horizon == 0 {
		test.Errorf("行が無くても番号は返るはずが %+v、%v でした", batch, err)
	}
}

// TestLogTailRepository_ReadAfterBySize は、大きい行を大きさの上限で区切ることを確かめる(1行は必ず返す)。
func TestLogTailRepository_ReadAfterBySize(test *testing.T) {
	db := openLogDB(test)
	repo := NewLogTailRepository(db)
	for second := range 2 {
		insertLog(test, db, logTenant, logWorkload, second, "pod", "stdout", strings.Repeat("a", tailBytes+1))
	}
	waitSettled(test, db)
	batch, err := repo.ReadAfter(test.Context(), model.LogQuery{TenantID: logTenant, WorkloadID: logWorkload}, model.LogPosition{})
	if err != nil || len(batch.Entries) != 1 || !batch.Full {
		test.Errorf("1行で残りありのはずが %d 行、%v、%v でした", len(batch.Entries), batch.Full, err)
	}
}
