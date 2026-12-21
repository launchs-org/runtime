//go:build dbtest

package migration_test

import (
	"context"
	"database/sql"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/launchs-org/migration"
	"github.com/launchs-org/migration/testdb"
)

// ひな形から作ったデータベースは適用済みなので、もう一度 Up しても何も起きず、テーブルも残っている。
func TestMigration_UpIsIdempotent(test *testing.T) {
	db, err := sql.Open("pgx", testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	for attempt := 1; attempt <= 2; attempt++ {
		if err := migration.Up(ctx, db); err != nil {
			test.Fatalf("%d 回目の適用に失敗しました: %v", attempt, err)
		}
	}

	var exists bool
	if err := db.QueryRowContext(ctx, "SELECT to_regclass('public.cluster') IS NOT NULL").Scan(&exists); err != nil {
		test.Fatal(err)
	}
	if !exists {
		test.Error("cluster テーブルがありません")
	}
}

// cluster テーブルは1行だけ。2行目(ID が 1 以外)は CHECK 制約で断られる。
func TestMigration_ClusterTableHasOneRow(test *testing.T) {
	db, err := sql.Open("pgx", testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	if _, err := db.ExecContext(ctx, "INSERT INTO cluster (id, cluster_uid, recorded_at) VALUES (1, 'uid-a', now())"); err != nil {
		test.Fatalf("1行目が入りません: %v", err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO cluster (id, cluster_uid, recorded_at) VALUES (2, 'uid-b', now())"); err == nil {
		test.Error("ID が 2 の行が入ってしまいました")
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO cluster (id, cluster_uid, recorded_at) VALUES (1, 'uid-c', now())"); err == nil {
		test.Error("同じ ID の行が入ってしまいました")
	}
}

// workloads の制約(name の形、type の組み合わせ、一意)は、アプリを通さなくても DB が守る。
func TestMigration_WorkloadConstraints(test *testing.T) {
	db, err := sql.Open("pgx", testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib,
		quota_volume_gib, quota_workloads, created_at, updated_at) VALUES ('00000000-0000-7000-8000-000000000001', 't', 't-1', 1, 1, 1, 1, 1, now(), now())`); err != nil {
		test.Fatal(err)
	}

	cases := []struct {
		name         string
		workloadName string
		workloadType string
		count        any
		generation   any
		valid        bool
	}{
		{"long_running は count と restart_generation が要る", "api", "long_running", 1, 0, true},
		{"long_running で count が NULL なら断る", "api", "long_running", nil, 0, false},
		{"long_running で restart_generation が NULL なら断る", "api", "long_running", 1, nil, false},
		{"job は count が NULL なら通る", "api", "job", nil, nil, true},
		{"job に count があれば断る", "api", "job", 1, nil, false},
		{"count が負なら断る", "api", "long_running", -1, 0, false},
		{"知らない type は断る", "api", "cron", 1, 0, false},
		{"大文字の name は断る", "Api", "long_running", 1, 0, false},
		{"- で終わる name は断る", "api-", "long_running", 1, 0, false},
		{"63 文字の name は通る", "abcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzabcdefghijk", "long_running", 1, 0, true},
		{"64 文字の name は断る", "abcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzabcdefghijkl", "long_running", 1, 0, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			// specs への外部キーはコミットのときに確かめるので、文の実行では断られない。
			// 試した行はロールバックで捨てて、ケースどうしが影響しないようにする
			transaction, err := db.BeginTx(ctx, nil)
			if err != nil {
				test.Fatal(err)
			}
			defer transaction.Rollback() //nolint:errcheck // 試した行を捨てるだけなので、失敗しても影響しない
			_, err = transaction.ExecContext(ctx, `INSERT INTO workloads (id, tenant_id, name, type, count, spec_version, restart_generation, created_at, updated_at)
				VALUES (gen_random_uuid(), '00000000-0000-7000-8000-000000000001', $1, $2, $3, 1, $4, now(), now())`,
				testCase.workloadName, testCase.workloadType, testCase.count, testCase.generation)
			if (err == nil) != testCase.valid {
				test.Errorf("通るかが %v のはずが %v でした", testCase.valid, err)
			}
		})
	}
}
