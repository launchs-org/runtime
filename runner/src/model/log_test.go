package model

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

// TestLogQuery_New は、絞り込みの検証と、読む向きの決まりを確かめる。
func TestLogQuery_New(test *testing.T) {
	forward := LogCursor{Time: time.Unix(100, 0), ID: 1}.Encode()
	backward := LogCursor{Backward: true, Time: time.Unix(100, 0), ID: 1}.Encode()
	const since = "2026-12-19T03:00:00Z"
	cases := []struct {
		name     string
		input    LogQueryInput
		field    string // 不正になる項目
		cursor   bool   // cursor が不正になる
		backward bool
	}{
		{name: "指定が無ければ新しい方から読む", input: LogQueryInput{}, backward: true},
		{name: "until だけでも新しい方から読む", input: LogQueryInput{Until: since}, backward: true},
		{name: "since があれば新しい方へ読む", input: LogQueryInput{Since: since}},
		{name: "follow の false は一覧", input: LogQueryInput{Follow: "false"}, backward: true},
		{name: "向きの合う cursor は使える", input: LogQueryInput{Since: since, Cursor: forward}},
		{name: "since が無いのに新しい方への cursor", input: LogQueryInput{Cursor: forward}, cursor: true},
		{name: "since があるのに古い方への cursor", input: LogQueryInput{Since: since, Cursor: backward}, cursor: true},
		{name: "形の違う cursor", input: LogQueryInput{Cursor: "abc"}, cursor: true},
		{name: "時刻の読めない since", input: LogQueryInput{Since: "yesterday"}, field: "since"},
		{name: "時刻の読めない until", input: LogQueryInput{Until: "2026-12-19"}, field: "until"},
		{name: "知らない stream", input: LogQueryInput{Stream: "both"}, field: "stream"},
		{name: "NUL を含む instance", input: LogQueryInput{Instance: "a\x00"}, field: "instance"},
		{name: "壊れた UTF-8 の instance", input: LogQueryInput{Instance: "\xff"}, field: "instance"},
		{name: "長すぎる instance", input: LogQueryInput{Instance: strings.Repeat("a", 254)}, field: "instance"},
		{name: "UUID でない workload_id", input: LogQueryInput{WorkloadID: "x"}, field: "workload_id"},
		{name: "追尾はまだ使えない", input: LogQueryInput{Follow: "true"}, field: "follow"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			testCase.input.Limit = 10
			query, err := NewLogQuery(testCase.input)
			var inputErr *InputError
			switch {
			case testCase.cursor:
				if !errors.Is(err, ErrInvalidCursor) {
					test.Fatalf("ErrInvalidCursor のはずが %v でした", err)
				}
			case testCase.field != "":
				if !errors.As(err, &inputErr) || inputErr.Problems[0].Field != testCase.field {
					test.Fatalf("%s の不正のはずが %v でした", testCase.field, err)
				}
			case err != nil || query.Backward != testCase.backward:
				test.Fatalf("Backward=%v のはずが %+v、%v でした", testCase.backward, query, err)
			}
		})
	}
}

// TestLogQuery_RoundsUpTime は、DB より細かい時刻を切り上げることを確かめる。
func TestLogQuery_RoundsUpTime(test *testing.T) {
	query, err := NewLogQuery(LogQueryInput{Since: "2026-12-19T12:00:00.000000001+09:00", Limit: 1})
	if err != nil {
		test.Fatal(err)
	}
	if want := time.Date(2026, 12, 19, 3, 0, 0, 1000, time.UTC); !query.Since.Equal(want) {
		test.Errorf("since が %v のはずが %v でした", want, *query.Since)
	}
}

// TestLogCursor_Decode は、cursor が元に戻り、DB に渡せない値を断ることを確かめる。
func TestLogCursor_Decode(test *testing.T) {
	cursor := LogCursor{Backward: true, Time: time.Date(2026, 12, 19, 1, 2, 3, 4000, time.UTC), ID: 42}
	got, err := DecodeLogCursor(cursor.Encode())
	if err != nil || got != cursor {
		test.Fatalf("元の値に戻るはずが %+v、%v でした", got, err)
	}
	for _, raw := range []string{"x|1|1", "f|a|1", "f|1|0", "f|1", "f|9223372036854775807|1"} {
		if _, err := DecodeLogCursor(base64.RawURLEncoding.EncodeToString([]byte(raw))); !errors.Is(err, ErrInvalidCursor) {
			test.Errorf("%q は ErrInvalidCursor のはずが %v でした", raw, err)
		}
	}
}

// TestLogPage_New は、どちらの向きでも古い順に返し、続きの位置が読んだ最後の行を指すことを確かめる。
func TestLogPage_New(test *testing.T) {
	older, newer := LogEntry{ID: 1, Time: time.Unix(1, 0).UTC()}, LogEntry{ID: 2, Time: time.Unix(2, 0).UTC()}

	page := NewLogPage([]LogEntry{newer, older}, true, true)
	cursor, err := DecodeLogCursor(page.NextCursor)
	if err != nil || page.Items[0].ID != 1 || cursor.ID != 1 || !cursor.Backward {
		test.Errorf("古い順で、続きは古い行のはずが %+v、%+v、%v でした", page.Items, cursor, err)
	}
	page = NewLogPage([]LogEntry{older, newer}, false, true)
	cursor, err = DecodeLogCursor(page.NextCursor)
	if err != nil || cursor.ID != 2 || cursor.Backward {
		test.Errorf("続きは新しい行のはずが %+v、%v でした", cursor, err)
	}
	if page = NewLogPage([]LogEntry{older}, false, false); page.NextCursor != "" {
		test.Errorf("最後のページの続きは空のはずが %q でした", page.NextCursor)
	}
}
