package repository

import (
	"strconv"
	"strings"
	"time"

	"github.com/launchs-org/logger/model"
)

// logsTable は、ログを書くテーブルの名前。
const logsTable = "logs"

// arrayLiteral は、PostgreSQL の配列の文字列表現({"a","b"})。
// Go の配列を引数に渡すと、GORM が IN の値の並びに展開してしまうので、1つの文字列にして渡し、SQL 側で配列に変換する。
type arrayLiteral string

// logColumns は、logger が書く logs の列を、列ごとの配列(文字列表現)にしたもの(id と xid は DB が決める)。
// INSERT の文は、これを unnest で行にするので、行の数で文が変わらない。
type logColumns struct {
	// 各列の値の並び(文字列表現)。名前は、書く列の名前に合わせる(列を書くサービスの確認が、この名前で読むため)
	Time, TenantID, WorkloadID, Instance, SpecVersion, Stream, Message, Partial []string
}

// newLogColumns は、capacity 行分の入れ物を作る。
func newLogColumns(capacity int) *logColumns {
	return &logColumns{
		Time: make([]string, 0, capacity), TenantID: make([]string, 0, capacity), WorkloadID: make([]string, 0, capacity),
		Instance: make([]string, 0, capacity), SpecVersion: make([]string, 0, capacity), Stream: make([]string, 0, capacity),
		Message: make([]string, 0, capacity), Partial: make([]string, 0, capacity),
	}
}

// add は、1行を各列に足す。
func (columns *logColumns) add(entry model.Entry) {
	columns.Time = append(columns.Time, entry.Time.UTC().Format(time.RFC3339Nano))
	columns.TenantID = append(columns.TenantID, entry.TenantID)
	columns.WorkloadID = append(columns.WorkloadID, entry.WorkloadID)
	columns.Instance = append(columns.Instance, entry.Instance)
	columns.SpecVersion = append(columns.SpecVersion, strconv.Itoa(entry.SpecVersion))
	columns.Stream = append(columns.Stream, entry.Stream)
	columns.Message = append(columns.Message, entry.Message)
	columns.Partial = append(columns.Partial, strconv.FormatBool(entry.Partial))
}

// TableName は、書くテーブルの名前を返す(列を書くサービスの確認が、この型を logger の書く表として読む)。
func (logColumns) TableName() string {
	return "logs"
}

// literal は、値の並びを PostgreSQL の配列の文字列表現にする。
// 値は全部引用符で囲み、引用符とバックスラッシュだけを、前にバックスラッシュを付けて書く(NUL は検証で取り除いてある)。
func literal(values []string) arrayLiteral {
	escaper := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	var builder strings.Builder
	builder.WriteByte('{')
	for index, value := range values {
		if index > 0 {
			builder.WriteByte(',')
		}
		builder.WriteByte('"')
		builder.WriteString(escaper.Replace(value))
		builder.WriteByte('"')
	}
	builder.WriteByte('}')
	return arrayLiteral(builder.String())
}
