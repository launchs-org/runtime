package e2e

import (
	"context"
	"database/sql"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// logsTimeout は、Workload が出したログが、Fluent Bit と logger を通って DB に入るのを待つ上限。
// Fluent Bit が新しいファイルを見つける間隔(5 秒)と、まとめ送りの間隔(1 秒)を含む。
const logsTimeout = 90 * time.Second

// logRow は、DB の logs の1行。
type logRow struct {
	ID          int64
	Time        time.Time
	TenantID    string
	WorkloadID  string
	Instance    string
	SpecVersion int
	Stream      string
	Message     string
	Partial     bool
}

// openDatabase は、検証用の DB に接続する(テストの最後に閉じる)。
func openDatabase(test *testing.T) *sql.DB {
	test.Helper()
	db, err := sql.Open("pgx", env.databaseURL)
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() {
		// 後片付けなので、閉じる失敗は見ない
		_ = db.Close()
	})
	return db
}

// logsOf は、Workload のログを、時刻と id の順に読む。
func logsOf(test *testing.T, db *sql.DB, workloadID string) []logRow {
	test.Helper()
	rows, err := db.QueryContext(test.Context(),
		"SELECT id, time, tenant_id::text, workload_id::text, instance, spec_version, stream, message, partial FROM logs WHERE workload_id = $1 ORDER BY time, id", workloadID)
	if err != nil {
		test.Fatalf("logs を読めません: %v", err)
	}
	defer func() {
		// 読み終えた後の片付けなので、閉じる失敗は見ない
		_ = rows.Close()
	}()
	var result []logRow
	for rows.Next() {
		var row logRow
		if err := rows.Scan(&row.ID, &row.Time, &row.TenantID, &row.WorkloadID, &row.Instance, &row.SpecVersion, &row.Stream, &row.Message, &row.Partial); err != nil {
			test.Fatal(err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		test.Fatal(err)
	}
	return result
}

// waitLogRows は、条件を満たす行が見つかるまで、Workload のログを読み続ける。見つかった全部の行を返す。
func waitLogRows(test *testing.T, db *sql.DB, workloadID, description string, condition func(rows []logRow) bool) []logRow {
	test.Helper()
	var rows []logRow
	eventually(test, logsTimeout, description, func() (bool, string, error) {
		rows = logsOf(test, db, workloadID)
		return condition(rows), fmt.Sprintf("%d 行", len(rows)), nil
	})
	return rows
}

// findRow は、本文が message に等しい行を返す。
func findRow(rows []logRow, message string) (logRow, bool) {
	for _, row := range rows {
		if row.Message == message {
			return row, true
		}
	}
	return logRow{}, false
}

// dockerRun は、検証用のコンテナを操作する docker のコマンドを実行する。コンテナの名前は、task e2e:run が決めた環境変数から来る。
func dockerRun(test *testing.T, arguments ...string) {
	test.Helper()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(test.Context()), 60*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "docker", arguments...).CombinedOutput() //nolint:gosec // 引数は、E2E の決めたコマンドと、task e2e:run が決めたコンテナの名前
	if err != nil {
		test.Fatalf("docker %s に失敗しました: %v(%s)", strings.Join(arguments, " "), err, output)
	}
}

// joinParts は、rows(時刻と id の順)の中で、本文が prefix で始まる行から、続きがある行(partial)が終わるまでをつなぐ。
// ランタイムが 16KiB ごとに分けた行を、使う側が元に戻す手順。見つからなければ found が false。
func joinParts(rows []logRow, prefix string) (joined string, found bool) {
	started := false
	var builder strings.Builder
	for _, row := range rows {
		if !started && !strings.HasPrefix(row.Message, prefix) {
			continue
		}
		started = true
		builder.WriteString(row.Message)
		if !row.Partial {
			return builder.String(), true
		}
	}
	return "", false
}
