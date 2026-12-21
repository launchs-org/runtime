// Package migration は実行基盤の DB のマイグレーション(番号付きの SQL)を持ち、順に適用する。
//
// SQL はこのパッケージに埋め込む。migrate のバイナリと、DB を使うテスト(testdb)の両方が、
// 同じ SQL を同じ方法で適用できるようにするため。
package migration

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"log/slog"

	"github.com/pressly/goose/v3"
)

// files は番号付きの SQL。ファイル名は goose の決まり(00001_名前.sql)にする。
//
//go:embed *.sql
var files embed.FS

// Files は埋め込んだ SQL を返す(testdb がひな形のデータベースの名前を決めるのに使う)。
func Files() embed.FS {
	return files
}

// Up はまだ適用していない SQL を、番号の順にすべて適用する。
// 適用済みの番号は goose のテーブル(goose_db_version)に記録されるので、2回目以降は何もしない。
func Up(ctx context.Context, db *sql.DB) error {
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files)
	if err != nil {
		return fmt.Errorf("マイグレーションの準備: %w", err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("マイグレーションの適用: %w", err)
	}
	for _, result := range results {
		slog.InfoContext(ctx, "マイグレーションを適用しました", "version", result.Source.Version, "file", result.Source.Path, "duration", result.Duration)
	}
	return nil
}
