package model

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
)

// TestQuery_New は、絞り込みの検証と、番号の範囲を確かめる。
func TestQuery_New(test *testing.T) {
	cases := []struct {
		name     string
		input    QueryInput
		from, to int
		field    string // 断られる項目。空なら通る
	}{
		{name: "指定なし", input: QueryInput{Limit: 1}},
		{name: "番号", input: QueryInput{Limit: 1000, Status: "404"}, from: 404, to: 404},
		{name: "番号の種類", input: QueryInput{Limit: 1, Status: "5xx"}, from: 500, to: 599},
		{name: "番号でない", input: QueryInput{Limit: 1, Status: "4x"}, field: "status"},
		{name: "0 で始まる", input: QueryInput{Limit: 1, Status: "0xx"}, field: "status"},
		{name: "件数が多すぎる", input: QueryInput{Limit: 1001}, field: "limit"},
		{name: "時刻でない", input: QueryInput{Limit: 1, Since: "昨日"}, field: "since"},
		{name: "DB が扱えない時刻", input: QueryInput{Limit: 1, Until: "0000-01-01T00:00:00Z"}, field: "until"},
		{name: "DB が扱えない文字", input: QueryInput{Limit: 1, Path: "/a\x00"}, field: "path"},
		{name: "長すぎるパス", input: QueryInput{Limit: 1, Path: strings.Repeat("a", 2049)}, field: "path"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			query, err := NewQuery("r", testCase.input)
			if testCase.field == "" {
				if err != nil || query.StatusFrom != testCase.from || query.StatusTo != testCase.to {
					test.Errorf("%d 〜 %d のはずが %+v %v でした", testCase.from, testCase.to, query, err)
				}
				return
			}
			var inputError *rule.InputError
			if !errors.As(err, &inputError) || !strings.Contains(err.Error(), testCase.field) {
				test.Errorf("%s で断るはずが %v でした", testCase.field, err)
			}
		})
	}
}

// TestQuery_Since は、マイクロ秒より細かい時刻を切り上げることを確かめる(since より前の行を混ぜないため)。
func TestQuery_Since(test *testing.T) {
	query, err := NewQuery("r", QueryInput{Limit: 1, Since: "2026-12-25T00:00:00.000000001Z"})
	if err != nil || !query.Since.Equal(time.Date(2026, 12, 25, 0, 0, 0, 1000, time.UTC)) {
		test.Errorf("切り上げるはずが %v %v でした", query.Since, err)
	}
}

// TestCursor_RoundTrip は、続きの位置が元に戻り、壊れたものを断ることを確かめる。
func TestCursor_RoundTrip(test *testing.T) {
	want := Cursor{Time: time.Date(2026, 12, 25, 1, 2, 3, 4000, time.UTC), ID: 9}
	if got, err := DecodeCursor(want.Encode()); err != nil || got != want {
		test.Errorf("%v のはずが %v %v でした", want, got, err)
	}
	for _, raw := range []string{"5", "5|0", "x|1", "5|1|2", "9223372036854775807|1"} {
		if _, err := NewQuery("r", QueryInput{Limit: 1, Cursor: base64.RawURLEncoding.EncodeToString([]byte(raw))}); !errors.Is(err, rule.ErrInvalidCursor) {
			test.Errorf("%q は断るはずが %v でした", raw, err)
		}
	}
	if _, err := DecodeCursor("!"); !errors.Is(err, rule.ErrInvalidCursor) {
		test.Errorf("base64 でないものは断るはずが %v でした", err)
	}
}

// TestPage_New は、1件多く読めたときだけ、返した最後のものを続きの位置にすることを確かめる。
func TestPage_New(test *testing.T) {
	entries := []Entry{{ID: 3, Time: time.Unix(3, 0).UTC()}, {ID: 2, Time: time.Unix(2, 0).UTC()}, {ID: 1, Time: time.Unix(1, 0).UTC()}}
	if page := NewPage(entries[:2], 2); page.NextCursor != "" || len(page.Items) != 2 {
		test.Errorf("続きは無いはずが %+v でした", page)
	}
	page := NewPage(entries, 2)
	if cursor, err := DecodeCursor(page.NextCursor); err != nil || cursor.ID != 2 || len(page.Items) != 2 {
		test.Errorf("2 件目が続きの位置のはずが %+v %v でした", cursor, err)
	}
}
