// Package model は、ログの行と、一覧と追尾の条件、続きの位置を持つ。
package model

import (
	"encoding/base64"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// ログの一覧の件数の範囲(runner/docs/openapi.yaml の LogLimit)。
const (
	DefaultLogLimit = 1000
	MaxLogLimit     = 10000
)

// MaxLogPageBytes は、1ページの message の合計の上限。長い行ばかりのときに、応答が大きくなりすぎないようにする。
const MaxLogPageBytes = 8 << 20

// maxLogInstanceBytes は、絞り込みの Instance の長さの上限(Kubernetes の名前の上限)。
const maxLogInstanceBytes = 253

// LogStream は、標準出力か標準エラーか。
type LogStream string

// LogStream の値。
const (
	LogStdout LogStream = "stdout"
	LogStderr LogStream = "stderr"
)

// LogEntry は、保存されている1行のログ。
type LogEntry struct {
	ID          int64
	Time        time.Time
	WorkloadID  sharedmodel.WorkloadID
	Instance    string
	SpecVersion int
	Stream      LogStream
	Message     string
	Partial     bool   // 続きがある行(ランタイムが長い行を分けたもの)
	Xid         uint64 // 書いたトランザクションの番号。追尾の順番に使う(一覧では 0)
}

// LogCursor は、ログの一覧の続きの位置。最後に返した行の時刻と id と、進む向きを持つ。
// 向きを持つのは、新しい方へ進むページと古い方へ進むページを取り違えると、同じ行を返し続けるため。
type LogCursor struct {
	Backward bool
	Time     time.Time
	ID       int64
}

// Encode は、中身を見せない文字列にする。
func (cursor LogCursor) Encode() string {
	direction := "f"
	if cursor.Backward {
		direction = "b"
	}
	raw := direction + "|" + strconv.FormatInt(cursor.Time.UnixMicro(), 10) + "|" + strconv.FormatInt(cursor.ID, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeLogCursor は、Encode した文字列を元に戻す。壊れていれば ErrInvalidCursor。
func DecodeLogCursor(encoded string) (LogCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return LogCursor{}, rule.ErrInvalidCursor
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 3 || (parts[0] != "f" && parts[0] != "b") {
		return LogCursor{}, rule.ErrInvalidCursor
	}
	micro, timeErr := strconv.ParseInt(parts[1], 10, 64)
	id, idErr := strconv.ParseInt(parts[2], 10, 64)
	if timeErr != nil || idErr != nil || id < 1 {
		return LogCursor{}, rule.ErrInvalidCursor
	}
	at := time.UnixMicro(micro).UTC()
	// DB が扱えない時刻を渡すと 500 になるので、ここで断る
	if !validLogTime(at) {
		return LogCursor{}, rule.ErrInvalidCursor
	}
	return LogCursor{Backward: parts[0] == "b", Time: at, ID: id}, nil
}

// validLogTime は、DB に渡せる範囲の時刻かを返す。
func validLogTime(at time.Time) bool {
	return at.Year() >= 1 && at.Year() <= 9999
}

// LogQueryInput は、ログの一覧の絞り込みの、まだ検証していない値。空の文字列は指定なし。
type LogQueryInput struct {
	Since      string
	Until      string
	Instance   string
	Stream     string
	WorkloadID string // Tenant のログの API だけが使う
	Cursor     string
	Follow     string
	Limit      int
	LimitGiven bool // limit が指定されたか(追尾では指定できない)
}

// LogQuery は、検証を通ったログの一覧の条件。どの Tenant と Workload かは service が入れる。
type LogQuery struct {
	TenantID   sharedmodel.TenantID
	WorkloadID sharedmodel.WorkloadID // 空なら Tenant の全体
	Since      *time.Time             // この時刻以降(含む)
	Until      *time.Time             // この時刻より前(含まない)
	Instance   string
	Stream     LogStream
	Limit      int
	Backward   bool       // 新しい方から古い方へ読むか
	After      *LogCursor // 前のページの続きの位置
}

// NewLogQuery は、入力を検証して LogQuery にする。不正な項目はまとめて返す。
//
// 向きは、cursor があれば cursor のもの、無ければ since があれば新しい方へ、無ければ新しい方から古い方へ。
func NewLogQuery(input LogQueryInput) (LogQuery, error) {
	var problems rule.Problems
	query := LogQuery{
		Instance: input.Instance, Stream: LogStream(input.Stream), Limit: input.Limit,
		Since: parseLogTime("since", input.Since, &problems),
		Until: parseLogTime("until", input.Until, &problems),
	}
	checkLogFilters(input, &query, &problems)
	if err := problems.Err(); err != nil {
		return LogQuery{}, err
	}

	query.Backward = query.Since == nil
	if input.Cursor != "" {
		cursor, err := DecodeLogCursor(input.Cursor)
		if err != nil {
			return LogQuery{}, err
		}
		// since の有無と向きが合わない cursor は、別の条件で取ったものなので断る
		if cursor.Backward != query.Backward {
			return LogQuery{}, rule.ErrInvalidCursor
		}
		query.After = &cursor
	}
	return query, nil
}

// checkLogFilters は、時刻と cursor 以外の絞り込みを確かめて、query に入れる。
func checkLogFilters(input LogQueryInput, query *LogQuery, problems *rule.Problems) {
	if query.Limit < 1 || query.Limit > MaxLogLimit {
		problems.Add("limit", "1 以上 "+strconv.Itoa(MaxLogLimit)+" 以下の整数にしてください")
	}
	// NUL と壊れた UTF-8 は、DB が受け付けず 500 になるので、ここで断る
	if len(input.Instance) > maxLogInstanceBytes || !utf8.ValidString(input.Instance) || strings.ContainsRune(input.Instance, 0) {
		problems.Add("instance", "Instance の ID の形ではありません")
	}
	if input.Stream != "" && query.Stream != LogStdout && query.Stream != LogStderr {
		problems.Add("stream", "stdout か stderr にしてください")
	}
	if input.WorkloadID != "" {
		id, err := uuid.Parse(input.WorkloadID)
		if err != nil {
			problems.Add("workload_id", "UUID にしてください")
		}
		query.WorkloadID = sharedmodel.WorkloadID(id.String())
	}
	// true は controller が追尾に振り分けるので、ここに来るのは一覧だけ
	if input.Follow != "" && input.Follow != "false" {
		problems.Add("follow", "true か false にしてください")
	}
}

// parseLogTime は、RFC 3339 の時刻を読む。空なら指定なし。
// DB の時刻はマイクロ秒までなので、より細かい指定は切り上げる(切り捨てると、since より前の行が混ざる)。
func parseLogTime(field, raw string, problems *rule.Problems) *time.Time {
	if raw == "" {
		return nil
	}
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err == nil {
		at = at.UTC().Add(time.Microsecond - time.Nanosecond).Truncate(time.Microsecond)
	}
	if err != nil || !validLogTime(at) {
		problems.Add(field, "RFC 3339 の時刻にしてください(例: 2026-12-19T03:00:00Z)")
		return nil
	}
	return &at
}

// LogPage は、ログの一覧の1ページ分。Items はいつも古い順。
type LogPage struct {
	Items      []LogEntry
	NextCursor string // 次のページを取るときに渡す。最後なら空
}

// NewLogPage は、読んだ向きの順に並んだ行から、応答の1ページを作る。
// more は、同じ向きにまだ行があるか。
func NewLogPage(entries []LogEntry, backward, more bool) LogPage {
	page := LogPage{Items: entries}
	if more && len(entries) > 0 {
		last := entries[len(entries)-1]
		page.NextCursor = LogCursor{Backward: backward, Time: last.Time, ID: last.ID}.Encode()
	}
	if backward {
		slices.Reverse(page.Items)
	}
	return page
}
