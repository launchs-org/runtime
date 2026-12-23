//go:build dbtest

package repository

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/log/model"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
)

const (
	logTenant        = sharedmodel.TenantID("01997a3e-0000-7000-8000-0000000000a1")
	logOtherTenant   = sharedmodel.TenantID("01997a3e-0000-7000-8000-0000000000a2")
	logWorkload      = sharedmodel.WorkloadID("01997a3e-0000-7000-8000-0000000000b1")
	logOtherWorkload = sharedmodel.WorkloadID("01997a3e-0000-7000-8000-0000000000b2")
)

// logBase は、テストの行の時刻の起点。
var logBase = time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC)

// openLogDB は、どの日の行も入る区画(DEFAULT)を持つ使い捨ての DB を開く。日ごとの区画は logger が作るもの。
func openLogDB(test *testing.T) *gorm.DB {
	test.Helper()
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE logs_all PARTITION OF logs DEFAULT").Error; err != nil {
		test.Fatal(err)
	}
	return db
}

// insertLog は、起点から second 秒後の行を入れる。
func insertLog(test *testing.T, db *gorm.DB, tenantID sharedmodel.TenantID, workloadID sharedmodel.WorkloadID, second int, instance, stream, message string) {
	test.Helper()
	err := db.Exec("INSERT INTO logs (time, tenant_id, workload_id, instance, spec_version, stream, message) VALUES (?, ?, ?, ?, 1, ?, ?)",
		logBase.Add(time.Duration(second)*time.Second), tenantID.String(), workloadID.String(), instance, stream, message).Error
	if err != nil {
		test.Fatal(err)
	}
}

// messages は、行の本文を並べる。
func messages(entries []model.LogEntry) []string {
	result := make([]string, 0, len(entries))
	for _, entry := range entries {
		result = append(result, entry.Message)
	}
	return result
}

// readAll は、続きが無くなるまでページをたどり、読んだ順に本文を集める。
func readAll(test *testing.T, repo *LogRepository, query model.LogQuery) []string {
	test.Helper()
	var result []string
	for range 100 {
		entries, more, err := repo.List(test.Context(), query)
		if err != nil {
			test.Fatal(err)
		}
		result = append(result, messages(entries)...)
		if !more {
			return result
		}
		last := entries[len(entries)-1]
		query.After = &model.LogCursor{Backward: query.Backward, Time: last.Time, ID: last.ID}
	}
	test.Fatal("ページが終わりません")
	return nil
}

// TestLogRepository_List は、絞り込みと、両方の向きのページを確かめる。
func TestLogRepository_List(test *testing.T) {
	db := openLogDB(test)
	repo := NewLogRepository(db)
	// 同じ時刻の行を混ぜる(時刻だけで区切ると、抜けるか重なる)
	for index, second := range []int{1, 2, 2, 2, 3} {
		insertLog(test, db, logTenant, logWorkload, second, "pod-a", "stdout", fmt.Sprint(index))
	}
	insertLog(test, db, logTenant, logOtherWorkload, 2, "pod-b", "stderr", "other-workload")
	insertLog(test, db, logOtherTenant, logWorkload, 2, "pod-a", "stdout", "other-tenant")

	since, until := logBase.Add(2*time.Second), logBase.Add(3*time.Second)
	base := model.LogQuery{TenantID: logTenant, WorkloadID: logWorkload, Limit: 2}
	cases := []struct {
		name   string
		change func(query *model.LogQuery)
		want   []string
	}{
		{name: "新しい方へ", change: func(*model.LogQuery) {}, want: []string{"0", "1", "2", "3", "4"}},
		{name: "古い方へ", change: func(query *model.LogQuery) { query.Backward = true }, want: []string{"4", "3", "2", "1", "0"}},
		{name: "since は含み until は含まない", change: func(query *model.LogQuery) { query.Since, query.Until = &since, &until }, want: []string{"1", "2", "3"}},
		{name: "Instance", change: func(query *model.LogQuery) { query.WorkloadID, query.Instance = "", "pod-b" }, want: []string{"other-workload"}},
		{name: "stream", change: func(query *model.LogQuery) { query.WorkloadID, query.Stream = "", model.LogStderr }, want: []string{"other-workload"}},
		{name: "別の Tenant の行は出ない", change: func(query *model.LogQuery) { query.WorkloadID = "" }, want: []string{"0", "1", "2", "3", "other-workload", "4"}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			query := base
			testCase.change(&query)
			if got := readAll(test, repo, query); !slices.Equal(got, testCase.want) {
				test.Errorf("%v のはずが %v でした", testCase.want, got)
			}
		})
	}
}

// TestLogRepository_ListBySize は、message の合計の上限で切り、続きから全部読めることを確かめる。
func TestLogRepository_ListBySize(test *testing.T) {
	db := openLogDB(test)
	repo := NewLogRepository(db)
	half := strings.Repeat("a", model.MaxLogPageBytes/2)
	for second := range 3 {
		insertLog(test, db, logTenant, logWorkload, second, "pod", "stdout", fmt.Sprint(second)+half[1:])
	}
	insertLog(test, db, logTenant, logWorkload, 3, "pod", "stdout", strings.Repeat("b", model.MaxLogPageBytes+1))

	query := model.LogQuery{TenantID: logTenant, Limit: 10}
	entries, more, err := repo.List(test.Context(), query)
	if err != nil || len(entries) != 2 || !more {
		test.Fatalf("2件で続きありのはずが %d 件、%v、%v でした", len(entries), more, err)
	}
	if got := readAll(test, repo, query); len(got) != 4 {
		test.Errorf("続きから 4 件すべて読めるはずが %d 件でした", len(got))
	}
}

// TestLogRepository_Owners は、Workload の Tenant と、Tenant があるかを、削除中でも答えることを確かめる。
func TestLogRepository_Owners(test *testing.T) {
	db := openLogDB(test)
	repo := NewLogRepository(db)
	if _, err := repo.WorkloadTenant(test.Context(), logWorkload); !errors.Is(err, rule.ErrWorkloadNotFound) {
		test.Errorf("ErrWorkloadNotFound のはずが %v でした", err)
	}
	if err := repo.CheckTenant(test.Context(), logTenant); !errors.Is(err, rule.ErrTenantNotFound) {
		test.Errorf("ErrTenantNotFound のはずが %v でした", err)
	}
	for _, statement := range []string{
		`INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib, quota_volume_gib, quota_workloads, delete_requested_at, created_at, updated_at)
			VALUES ('` + logTenant.String() + `', 'tenant', 't-aa', 1, 1, 1, 1, 1, now(), now(), now())`,
		// Spec の行を作らずに確かめるため、外部キーを外す
		`SET session_replication_role = replica;
		INSERT INTO workloads (id, tenant_id, name, type, count, spec_version, restart_generation, generation, created_at, updated_at)
			VALUES ('` + logWorkload.String() + `', '` + logTenant.String() + `', 'web', 'long_running', 1, 1, 0, 1, now(), now());
		SET session_replication_role = DEFAULT`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			test.Fatal(err)
		}
	}
	if tenantID, err := repo.WorkloadTenant(test.Context(), logWorkload); err != nil || tenantID != logTenant {
		test.Errorf("%s のはずが %s、%v でした", logTenant, tenantID, err)
	}
	if err := repo.CheckTenant(test.Context(), logTenant); err != nil {
		test.Errorf("削除中でもログは読めるはずが %v でした", err)
	}
}
