package model

import (
	"testing"
	"time"
)

// TestDay_Name は、日から子の表の名前と範囲が、UTC の日付だけで決まることを確かめる。
func TestDay_Name(test *testing.T) {
	tokyo := time.FixedZone("JST", 9*3600)
	// 日本時間の 2026-12-23 07:00 は、UTC では 2026-12-22 22:00
	day := NewDay(time.Date(2026, 12, 23, 7, 0, 0, 0, tokyo))
	if day.PartitionName("logs") != "logs_20261222" || day.String() != "20261222" {
		test.Errorf("名前は logs_20261222 のはずが %s でした", day.PartitionName("logs"))
	}
	from, to := day.RangeSQL()
	if from != "2026-12-22 00:00:00+00" || to != "2026-12-23 00:00:00+00" {
		test.Errorf("範囲が違います: %s %s", from, to)
	}
	if !day.Start().Equal(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)) || !day.End().Equal(day.AddDays(1).Start()) {
		test.Error("始まりと終わりが違います")
	}
	if day.AddDays(-1).PartitionName("logs") != "logs_20261221" {
		test.Error("前の日の名前が違います")
	}
}

// TestParsePartitionName は、日の形の名前だけを読み、それ以外を読まないことを確かめる。
func TestDay_ParsePartitionName(test *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
		ok    bool
	}{
		{name: "日の形は読める", input: "logs_20261222", want: "logs_20261222", ok: true},
		{name: "桁が足りなければ読まない", input: "logs_2026122", ok: false},
		{name: "存在しない日は読まない", input: "logs_20261340", ok: false},
		{name: "別の名前は読まない", input: "logs_backup", ok: false},
		{name: "接頭辞が違えば読まない", input: "other_20261222", ok: false},
		{name: "親の表そのものは読まない", input: "logs", ok: false},
		{name: "後ろに文字が付いていれば読まない", input: "logs_20261222_old", ok: false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			day, ok := ParsePartitionName("logs", testCase.input)
			if ok != testCase.ok || (ok && day.PartitionName("logs") != testCase.want) {
				test.Errorf("ok=%v name=%s、期待は %v %s", ok, day.PartitionName("logs"), testCase.ok, testCase.want)
			}
		})
	}
}
