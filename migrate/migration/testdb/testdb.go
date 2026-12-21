// Package testdb は DB を使うテストのために、使い捨てのデータベースを作る。
//
// 最初に、マイグレーションを適用したひな形のデータベースを1つ作り、テストごとにそこから複製する
// (CREATE DATABASE ... TEMPLATE ...)。テストどうしが互いのデータに触れず、
// テストのたびにマイグレーションを流すより速いため(dev-docs/testing.md)。
package testdb

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"sort"
	"sync"
	"testing"
	"time"

	// database/sql から PostgreSQL を使うためのドライバー(名前は "pgx")
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/launchs-org/migration"
)

// environmentKey はテストで使う PostgreSQL の接続文字列を渡す環境変数。task test が渡す。
const environmentKey = "TEST_DATABASE_URL"

// templateLockKey はひな形を作る間に取るロックの鍵。
// go test はパッケージごとに別のプロセスで動くので、複数のプロセスが同時にひな形を作らないようにする。
const templateLockKey = 7410_2026_1219

// 1つのプロセスの中では、ひな形を1回だけ用意する。テストの補助のパッケージで、
// 複数のテストが同じひな形を共有する必要があり、引数では受け渡せないため、グローバルに持つ。
var (
	templateOnce sync.Once //nolint:gochecknoglobals // プロセスで1回だけひな形を作るための状態(上のとおり)
	templateName string    //nolint:gochecknoglobals // 同上
	templateErr  error     //nolint:gochecknoglobals // 同上
)

// Create は使い捨てのデータベースを作り、その接続文字列を返す。テストが終わると消す。
// TEST_DATABASE_URL が無ければ、テストを失敗にする。飛ばすと、確かめていないことに気づかないため。
func Create(test testing.TB) string {
	test.Helper()
	baseURL := os.Getenv(environmentKey)
	if baseURL == "" {
		test.Fatalf("%s が設定されていません。DB を使うテストは task test で動かしてください", environmentKey)
	}

	templateOnce.Do(func() {
		templateName, templateErr = prepareTemplate(baseURL)
	})
	if templateErr != nil {
		test.Fatalf("ひな形のデータベースの準備: %v", templateErr)
	}

	admin, err := sql.Open("pgx", baseURL)
	if err != nil {
		test.Fatalf("PostgreSQL への接続: %v", err)
	}
	defer admin.Close()

	name := "launchs_test_" + randomSuffix(test)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// データベース名は自分で作った英数字だけなので、識別子として直接埋め込んでよい
	if _, err := admin.ExecContext(ctx, fmt.Sprintf(`CREATE DATABASE %q TEMPLATE %q`, name, templateName)); err != nil {
		test.Fatalf("テスト用のデータベースの作成: %v", err)
	}

	test.Cleanup(func() {
		dropAdmin, err := sql.Open("pgx", baseURL)
		if err != nil {
			test.Errorf("PostgreSQL への接続: %v", err)
			return
		}
		defer dropAdmin.Close()
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer dropCancel()
		// テストが閉じ忘れた接続があっても消せるように FORCE を付ける
		if _, err := dropAdmin.ExecContext(dropCtx, fmt.Sprintf(`DROP DATABASE IF EXISTS %q WITH (FORCE)`, name)); err != nil {
			test.Errorf("テスト用のデータベースの削除: %v", err)
		}
	})

	return withDatabase(test, baseURL, name)
}

// prepareTemplate はマイグレーションを適用したひな形のデータベースを用意し、その名前を返す。
// 名前には SQL の中身のハッシュを入れる。SQL を変えると別のひな形になるので、古いひな形を使うことが無い。
func prepareTemplate(baseURL string) (string, error) {
	digest, err := migrationDigest()
	if err != nil {
		return "", err
	}
	name := "launchs_template_" + digest

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	admin, err := sql.Open("pgx", baseURL)
	if err != nil {
		return "", err
	}
	defer admin.Close()
	// ロックは接続に結び付くので、1本の接続で取って外す
	conn, err := admin.Conn(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", templateLockKey); err != nil {
		return "", fmt.Errorf("ひな形のロック: %w", err)
	}
	defer func() {
		// 外せなくても、接続を閉じればロックは外れるので、結果は見ない
		_, _ = conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", templateLockKey)
	}()

	var exists bool
	if err := conn.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil {
		return "", err
	}
	if exists {
		return name, nil
	}

	// 作っている途中で止まっても、壊れたひな形を使わないように、別の名前で作ってから名前を変える
	building := name + "_building"
	if _, err := conn.ExecContext(ctx, fmt.Sprintf(`DROP DATABASE IF EXISTS %q WITH (FORCE)`, building)); err != nil {
		return "", err
	}
	if _, err := conn.ExecContext(ctx, fmt.Sprintf(`CREATE DATABASE %q`, building)); err != nil {
		return "", err
	}
	if err := migrateDatabase(ctx, baseURL, building); err != nil {
		return "", err
	}
	if _, err := conn.ExecContext(ctx, fmt.Sprintf(`ALTER DATABASE %q RENAME TO %q`, building, name)); err != nil {
		return "", err
	}

	// SQL を変える前の古いひな形は、もう使わないので消す
	oldTemplates, err := listOldTemplates(ctx, conn, name)
	if err != nil {
		return "", err
	}
	for _, oldName := range oldTemplates {
		_, _ = conn.ExecContext(ctx, fmt.Sprintf(`DROP DATABASE IF EXISTS %q WITH (FORCE)`, oldName))
	}
	return name, nil
}

// migrateDatabase は指定したデータベースにマイグレーションを適用する。
func migrateDatabase(ctx context.Context, baseURL, name string) error {
	targetURL, err := replaceDatabase(baseURL, name)
	if err != nil {
		return err
	}
	target, err := sql.Open("pgx", targetURL)
	if err != nil {
		return err
	}
	// ひな形から複製するときは、ひな形に誰も接続していない必要があるので、必ず閉じる
	defer target.Close()
	return migration.Up(ctx, target)
}

// migrationDigest は埋め込んだ SQL の名前と中身から、短いハッシュを作る。
func migrationDigest() (string, error) {
	files := migration.Files()
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return "", err
	}
	sort.Strings(names)
	hasher := sha256.New()
	for _, name := range names {
		content, err := fs.ReadFile(files, name)
		if err != nil {
			return "", err
		}
		hasher.Write([]byte(name))
		hasher.Write(content)
	}
	return hex.EncodeToString(hasher.Sum(nil))[:16], nil
}

// withDatabase は接続文字列のデータベース名を差し替える。失敗したらテストを止める。
func withDatabase(test testing.TB, baseURL, name string) string {
	test.Helper()
	replaced, err := replaceDatabase(baseURL, name)
	if err != nil {
		test.Fatal(err)
	}
	return replaced
}

// replaceDatabase は接続文字列(URL の形)のデータベース名を差し替える。
func replaceDatabase(baseURL, name string) (string, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("%s を URL として読めません", environmentKey)
	}
	parsed.Path = "/" + name
	return parsed.String(), nil
}

// randomSuffix はデータベース名に付ける、ぶつからない英数字を作る。
func randomSuffix(test testing.TB) string {
	test.Helper()
	buffer := make([]byte, 8)
	if _, err := rand.Read(buffer); err != nil {
		test.Fatal(err)
	}
	return hex.EncodeToString(buffer)
}

// listOldTemplates は、今のひな形(current)以外の、古いひな形の名前を返す。
// 消す前に読み終えて rows を閉じておくため、一覧を作る処理を分けている(同じ接続で DROP を流すので)。
func listOldTemplates(ctx context.Context, conn *sql.Conn, current string) ([]string, error) {
	rows, err := conn.QueryContext(ctx, "SELECT datname FROM pg_database WHERE datname LIKE 'launchs_template_%' AND datname <> $1", current)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}
