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
