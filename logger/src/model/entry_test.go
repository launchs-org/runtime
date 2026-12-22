package model

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// testNow は、テストの「いま」。
func testNow() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) }

const (
	testTenant   = "0192f3a0-0000-7000-8000-000000000001"
	testWorkload = "0192f3a0-0000-7000-8000-000000000002"
)

// newTestPolicy は、行の上限 maxLine、保存期間 7 日の決まりを作る。
func newTestPolicy(test *testing.T, maxLine int) EntryPolicy {
	test.Helper()
	retention, err := NewRetention(7)
	if err != nil {
		test.Fatal(err)
	}
	policy, err := NewEntryPolicy(maxLine, retention)
	if err != nil {
		test.Fatal(err)
	}
	return policy
}

// validRaw は、検証を通る1件を返す。
func validRaw() RawEntry {
	return RawEntry{
		Time: "2026-12-22T11:59:59.123456789Z", Stream: "stdout", Message: "hello", Instance: "api-abc-123",
		ManagedBy: "runner", TenantID: testTenant, WorkloadID: testWorkload, SpecVersion: "3",
	}
}

// TestEntryPolicy_BuildLabels は、ラベルがそろったものだけを受け取り、ID を UUID として確かめることを確かめる。
func TestEntryPolicy_BuildLabels(test *testing.T) {
	cases := []struct {
		name    string
		change  func(*RawEntry)
		wantErr error
	}{
		{name: "そろっていれば受け取る", change: func(*RawEntry) {}},
		{name: "managed-by が runner でなければ捨てる", change: func(raw *RawEntry) { raw.ManagedBy = "other" }, wantErr: ErrInvalidLabels},
		{name: "managed-by が無ければ捨てる", change: func(raw *RawEntry) { raw.ManagedBy = "" }, wantErr: ErrInvalidLabels},
		{name: "tenant-id が無ければ捨てる", change: func(raw *RawEntry) { raw.TenantID = "" }, wantErr: ErrInvalidLabels},
		{name: "tenant-id が UUID でなければ捨てる", change: func(raw *RawEntry) { raw.TenantID = "not-a-uuid" }, wantErr: ErrInvalidLabels},
		{name: "workload-id が UUID でなければ捨てる", change: func(raw *RawEntry) { raw.WorkloadID = strings.Repeat("g", 36) }, wantErr: ErrInvalidLabels},
		{name: "ハイフンの位置が違う UUID は捨てる", change: func(raw *RawEntry) { raw.WorkloadID = "0192f3a00000-7000-8000-0000-00000000000002"[:36] }, wantErr: ErrInvalidLabels},
		{name: "spec-version が数でなければ捨てる", change: func(raw *RawEntry) { raw.SpecVersion = "v1" }, wantErr: ErrInvalidLabels},
		{name: "spec-version が 0 なら捨てる", change: func(raw *RawEntry) { raw.SpecVersion = "0" }, wantErr: ErrInvalidLabels},
		{name: "spec-version が int32 を超えたら捨てる", change: func(raw *RawEntry) { raw.SpecVersion = "2147483648" }, wantErr: ErrInvalidLabels},
		{name: "Instance が空なら捨てる", change: func(raw *RawEntry) { raw.Instance = "" }, wantErr: ErrInvalidLabels},
		{name: "Instance が 253 バイトを超えたら捨てる", change: func(raw *RawEntry) { raw.Instance = strings.Repeat("a", 254) }, wantErr: ErrInvalidLabels},
		{name: "stream が stdout と stderr 以外なら捨てる", change: func(raw *RawEntry) { raw.Stream = "stdin" }, wantErr: ErrInvalidStream},
	}
	policy := newTestPolicy(test, 100)
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			raw := validRaw()
			testCase.change(&raw)
			_, err := policy.Build(raw, testNow())
			if !errors.Is(err, testCase.wantErr) {
				test.Fatalf("期待は %v、結果は %v", testCase.wantErr, err)
			}
		})
	}
}

// TestEntryPolicy_BuildNormalizes は、ID を小文字にし、時刻をマイクロ秒に切って UTC にすることを確かめる。
func TestEntryPolicy_BuildNormalizes(test *testing.T) {
	policy := newTestPolicy(test, 100)
	raw := validRaw()
	raw.TenantID = strings.ToUpper(testTenant)
	raw.Time = "2026-12-22T20:59:59.123456789+09:00"
	entry, err := policy.Build(raw, testNow())
	if err != nil {
		test.Fatal(err)
	}
	if entry.TenantID != testTenant {
		test.Errorf("ID が小文字になっていません: %s", entry.TenantID)
	}
	want := time.Date(2026, 12, 22, 11, 59, 59, 123456000, time.UTC)
	if !entry.Time.Equal(want) || entry.Time.Location() != time.UTC {
		test.Errorf("時刻は %v のはずが %v でした", want, entry.Time)
	}
	if entry.SpecVersion != 3 || entry.Stream != "stdout" || entry.Instance != "api-abc-123" {
		test.Errorf("値が違います: %+v", entry)
	}
}

// TestEntryPolicy_BuildTime は、読めない時刻と先すぎる時刻を受け取った時刻にし、古すぎる時刻を捨てることを確かめる。
func TestEntryPolicy_BuildTime(test *testing.T) {
	cases := []struct {
		name    string
		value   string
		want    time.Time
		wantErr error
	}{
		{name: "読めない時刻は受け取った時刻にする", value: "昨日", want: testNow()},
		{name: "空の時刻は受け取った時刻にする", value: "", want: testNow()},
		{name: "ちょうど 1 日先までは、そのまま受け取る", value: "2026-12-23T12:00:00Z", want: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)},
		{name: "1 日より先の時刻は受け取った時刻にする", value: "2026-12-23T12:00:00.000001Z", want: testNow()},
		{name: "保存期間の境目ちょうどは受け取る", value: "2026-12-15T12:00:00Z", want: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)},
		{name: "保存期間より古ければ捨てる", value: "2026-12-15T11:59:59Z", wantErr: ErrTooOld},
	}
	policy := newTestPolicy(test, 100)
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			raw := validRaw()
			raw.Time = testCase.value
			entry, err := policy.Build(raw, testNow())
			if !errors.Is(err, testCase.wantErr) {
				test.Fatalf("期待は %v、結果は %v", testCase.wantErr, err)
			}
			if err == nil && !entry.Time.Equal(testCase.want) {
				test.Errorf("時刻は %v のはずが %v でした", testCase.want, entry.Time)
			}
		})
	}
}

// TestEntryPolicy_BuildMessage は、行の切り詰めの境界と、文字の扱いを確かめる。
func TestEntryPolicy_BuildMessage(test *testing.T) {
	const marker = "…(切り詰めました)"
	cases := []struct {
		name          string
		maxLine       int
		message       string
		want          string
		wantTruncated bool
	}{
		{name: "上限ちょうどは切らない", maxLine: 5, message: "abcde", want: "abcde"},
		{name: "上限を 1 バイト超えたら切って印を付ける", maxLine: 5, message: "abcdef", want: "abcde" + marker, wantTruncated: true},
		{name: "空の行はそのまま", maxLine: 5, message: "", want: ""},
		{name: "文字の途中では切らない(3 バイトの文字の途中)", maxLine: 4, message: "あいう", want: "あ" + marker, wantTruncated: true},
		{name: "文字の境目ちょうどで切れる", maxLine: 6, message: "あいう", want: "あい" + marker, wantTruncated: true},
		{name: "4 バイトの文字の途中でも切らない", maxLine: 5, message: "ab😀c", want: "ab" + marker, wantTruncated: true},
		{name: "上限が文字より小さければ印だけになる", maxLine: 2, message: "あ", want: marker, wantTruncated: true},
		{name: "NUL は取り除く", maxLine: 20, message: "a\x00b\x00", want: "ab"},
		{name: "壊れた UTF-8 は置き換え文字にする", maxLine: 20, message: "a\xffb", want: "a�b"},
		{name: "NUL を取り除いた後の長さで上限を見る", maxLine: 3, message: "a\x00b\x00c", want: "abc"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			policy := newTestPolicy(test, testCase.maxLine)
			raw := validRaw()
			raw.Message = testCase.message
			entry, err := policy.Build(raw, testNow())
			if err != nil {
				test.Fatal(err)
			}
			if entry.Message != testCase.want || entry.Truncated() != testCase.wantTruncated {
				test.Errorf("message=%q truncated=%v、期待は %q %v", entry.Message, entry.Truncated(), testCase.want, testCase.wantTruncated)
			}
			if !utf8.ValidString(entry.Message) || strings.ContainsRune(entry.Message, 0) {
				test.Error("保存できない文字が残っています")
			}
		})
	}
}

// TestDropReason は、捨てた理由が、メトリクスの決まった値になることを確かめる。
func TestEntry_DropReason(test *testing.T) {
	cases := map[error]string{
		ErrInvalidLabels: "invalid_labels", ErrInvalidStream: "invalid_stream", ErrTooOld: "too_old",
		ErrMalformed: "malformed", errors.New("その他"): "malformed",
	}
	for err, want := range cases {
		if got := DropReason(err); got != want {
			test.Errorf("%v の理由は %s のはずが %s でした", err, want, got)
		}
	}
}

// TestNewEntryPolicy_Invalid は、行の上限が 1 未満の決まりを作れないことを確かめる。
func TestNewEntryPolicy_Invalid(test *testing.T) {
	if _, err := NewEntryPolicy(0, Retention{days: 7}); err == nil {
		test.Fatal("行の上限が 0 の決まりが作れてしまいました")
	}
}

// TestEntryPolicy_BuildPartial は、続きの印(partial)が "true" のときだけ、続きがある行として扱うことを確かめる。
func TestEntryPolicy_BuildPartial(test *testing.T) {
	for value, want := range map[string]bool{"true": true, "false": false, "": false, "TRUE": false} {
		raw := validRaw()
		raw.Partial = value
		entry, err := newTestPolicy(test, 100).Build(raw, time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC))
		if err != nil || entry.Partial != want {
			test.Errorf("partial=%q は %v のはずが %v、%v でした", value, want, entry.Partial, err)
		}
	}
}
