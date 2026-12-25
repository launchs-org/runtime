// Package model は、アクセスログの1件と、一覧の条件、続きの位置を持つ。
package model

import (
	"encoding/base64"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// 一覧の件数の範囲(runner/docs/openapi.yaml の AccessLogLimit)。
const (
	DefaultLimit = 100
	MaxLimit     = 1000
)

// maxPathBytes は、絞り込みのパスの長さの上限(logger が残すパスの長さの上限と同じ)。
const maxPathBytes = 2048

// ErrRouteNotFound は、Route が無い(消え終わった)ことを表す(API では 404)。
var ErrRouteNotFound = errors.New("Route が見つかりません")

// Entry は、保存されている1件のアクセス。
type Entry struct {
	ID         int64
	Time       time.Time
	WorkloadID sharedmodel.WorkloadID // 受けたときの向け先
	Method     string
	Host       string
	Path       string
	Status     int
	Duration   time.Duration
	SentBytes  int64
	ClientIP   *string // 残さない設定か、分からなければ nil
}

// Cursor は、一覧の続きの位置。最後に返したものの時刻と id。
type Cursor struct {
	Time time.Time
	ID   int64
}

// Encode は、中身を見せない文字列にする。
func (cursor Cursor) Encode() string {
	raw := strconv.FormatInt(cursor.Time.UnixMicro(), 10) + "|" + strconv.FormatInt(cursor.ID, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeCursor は、Encode した文字列を元に戻す。壊れていれば rule.ErrInvalidCursor。
func DecodeCursor(encoded string) (Cursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return Cursor{}, rule.ErrInvalidCursor
	}
	timeText, idText, _ := strings.Cut(string(raw), "|")
	micro, timeErr := strconv.ParseInt(timeText, 10, 64)
	id, idErr := strconv.ParseInt(idText, 10, 64)
	at := time.UnixMicro(micro).UTC()
	// DB が扱えない時刻を渡すと 500 になるので、ここで断る
	if timeErr != nil || idErr != nil || id < 1 || !validTime(at) {
		return Cursor{}, rule.ErrInvalidCursor
	}
	return Cursor{Time: at, ID: id}, nil
}

// validTime は、DB に渡せる範囲の時刻かを返す。
func validTime(at time.Time) bool {
	return at.Year() >= 1 && at.Year() <= 9999
}

// QueryInput は、一覧の絞り込みの、まだ検証していない値。空の文字列は指定なし。
type QueryInput struct {
	Since  string
	Until  string
	Status string // 404 のような番号か、4xx のような番号の種類
	Path   string // 前方一致
	Cursor string
	Limit  int
}

// Query は、検証を通った一覧の条件。
type Query struct {
	RouteID    sharedmodel.RouteID
	Since      *time.Time // この時刻以降(含む)
	Until      *time.Time // この時刻より前(含まない)
	StatusFrom int        // この番号以上。0 なら絞らない
	StatusTo   int        // この番号以下
	PathPrefix string
	Limit      int
	After      *Cursor // 前のページの続きの位置
}

// ParseRouteID は、文字列を Route の ID として読む。UUID でなければ、あり得ない ID なので ErrRouteNotFound。
func ParseRouteID(raw string) (sharedmodel.RouteID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return "", ErrRouteNotFound
	}
	return sharedmodel.RouteID(id.String()), nil
}

// NewQuery は、入力を検証して Query にする。不正な項目はまとめて返す。
func NewQuery(id sharedmodel.RouteID, input QueryInput) (Query, error) {
	var problems rule.Problems
	query := Query{
		RouteID: id, PathPrefix: input.Path, Limit: input.Limit,
		Since: parseTime("since", input.Since, &problems), Until: parseTime("until", input.Until, &problems),
	}
	query.StatusFrom, query.StatusTo = parseStatus(input.Status, &problems)
	if input.Limit < 1 || input.Limit > MaxLimit {
		problems.Add("limit", "1 以上 "+strconv.Itoa(MaxLimit)+" 以下の整数にしてください")
	}
	// NUL と壊れた UTF-8 は、DB が受け付けず 500 になるので、ここで断る
	if len(input.Path) > maxPathBytes || !utf8.ValidString(input.Path) || strings.ContainsRune(input.Path, 0) {
		problems.Add("path", strconv.Itoa(maxPathBytes)+" バイト以下の文字列にしてください")
	}
	if err := problems.Err(); err != nil {
		return Query{}, err
	}
	if input.Cursor != "" {
		cursor, err := DecodeCursor(input.Cursor)
		if err != nil {
			return Query{}, err
		}
		query.After = &cursor
	}
	return query, nil
}

// statusPattern は、絞り込みの番号の形(404 か 4xx)。
var statusPattern = regexp.MustCompile(`^[1-9](xx|[0-9]{2})$`)

// parseStatus は、番号の絞り込みを、範囲にする。空なら 0 と 0。
func parseStatus(raw string, problems *rule.Problems) (from, to int) {
	if raw == "" {
		return 0, 0
	}
	if !statusPattern.MatchString(raw) {
		problems.Add("status", "404 のような番号か、4xx のような書き方にしてください")
		return 0, 0
	}
	if first, isClass := strings.CutSuffix(raw, "xx"); isClass {
		from = int(first[0]-'0') * 100
		return from, from + 99
	}
	number, err := strconv.Atoi(raw)
	if err != nil {
		problems.Add("status", "404 のような番号か、4xx のような書き方にしてください")
	}
	return number, number
}

// parseTime は、RFC 3339 の時刻を読む。空なら指定なし。
// DB の時刻はマイクロ秒までなので、より細かい指定は切り上げる(切り捨てると、since より前の行が混ざる)。
func parseTime(field, raw string, problems *rule.Problems) *time.Time {
	if raw == "" {
		return nil
	}
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err == nil {
		at = at.UTC().Add(time.Microsecond - time.Nanosecond).Truncate(time.Microsecond)
	}
	if err != nil || !validTime(at) {
		problems.Add(field, "RFC 3339 の時刻にしてください(例: 2026-12-19T03:00:00Z)")
		return nil
	}
	return &at
}

// Page は、一覧の1ページ分。新しい順。
type Page struct {
	Items      []Entry
	NextCursor string // 次のページを取るときに渡す。最後なら空
}

// NewPage は、limit より1件多く読んだ結果から、1ページを作る。
func NewPage(entries []Entry, limit int) Page {
	if len(entries) <= limit {
		return Page{Items: entries}
	}
	entries = entries[:limit]
	last := entries[limit-1]
	return Page{Items: entries, NextCursor: Cursor{Time: last.Time, ID: last.ID}.Encode()}
}
