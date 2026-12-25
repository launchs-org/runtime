package model

import (
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
)

// TestQuery_New は、省いた条件の補い方と、点の間隔と範囲の決まりを確かめる。
func TestQuery_New(test *testing.T) {
	// 枠の境目から 10 秒たち、直前の枠の値がそろった時刻
	now := time.Date(2026, 12, 25, 12, 0, 10, 0, time.UTC)
	ago := func(length time.Duration) *time.Time { at := now.Add(-length); return &at }
	seconds := func(value int) *int { return &value }
	cases := []struct {
		name    string
		input   QueryInput
		step    time.Duration // 0 なら断る
		length  time.Duration
		minutes bool
	}{
		{name: "省けば、直前の 1 時間を 30 秒ごと", step: 30 * time.Second, length: time.Hour},
		{name: "24 時間なら、そのままの値から 5 分ごと", input: QueryInput{Since: ago(24 * time.Hour)}, step: 5 * time.Minute, length: 24 * time.Hour},
		{name: "7 日なら、まとめから 1 時間ごと", input: QueryInput{Since: ago(7 * 24 * time.Hour)}, step: time.Hour, length: 7 * 24 * time.Hour, minutes: true},
		{name: "昔の短い範囲は、まとめから 1 分ごと", input: QueryInput{Since: ago(49 * time.Hour), Until: ago(48 * time.Hour)}, step: time.Minute, length: time.Hour, minutes: true},
		{name: "間隔を決められる", input: QueryInput{StepSeconds: seconds(90)}, step: 90 * time.Second, length: time.Hour},
		{name: "枠の倍数でない間隔は断る", input: QueryInput{StepSeconds: seconds(45)}},
		{name: "細かすぎる間隔は断る", input: QueryInput{StepSeconds: seconds(29)}},
		{name: "昔の範囲に 1 分未満の間隔は断る", input: QueryInput{Since: ago(25 * time.Hour), Until: ago(24*time.Hour + 50*time.Minute), StepSeconds: seconds(30)}},
		{name: "桁があふれる間隔は断る", input: QueryInput{StepSeconds: seconds(1 << 62)}},
		{name: "点が多すぎれば断る", input: QueryInput{Since: ago(24 * time.Hour), StepSeconds: seconds(60)}},
		{name: "since と until が同じなら断る", input: QueryInput{Since: ago(0)}},
		{name: "長すぎる範囲は断る", input: QueryInput{Since: ago(501 * 24 * time.Hour)}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			query, err := NewQuery("w", testCase.input, now)
			if testCase.step == 0 {
				var inputErr *rule.InputError
				if !errors.As(err, &inputErr) {
					test.Fatalf("入力の間違いとして断るはずが %v でした(%+v)", err, query)
				}
				return
			}
			if err != nil || query.Step != testCase.step || query.Until.Sub(query.Since) != testCase.length || query.Minutes != testCase.minutes || query.WorkloadID != "w" {
				test.Errorf("条件が違います: %+v(%v)", query, err)
			}
		})
	}
}

// TestQuery_Aligned は、範囲を枠の境目にそろえ、値のそろわない最後の枠を返さないことを確かめる。
func TestQuery_Aligned(test *testing.T) {
	at := func(minute, second int) time.Time { return time.Date(2026, 12, 25, 12, minute, second, 0, time.UTC) }
	cases := []struct {
		name         string
		now          time.Time
		since, until time.Time
	}{
		{name: "途中の枠は返さない", now: at(10, 25), since: at(0, 0), until: at(10, 0)},
		{name: "終わったばかりの枠は、まだ返さない", now: at(10, 5), since: at(0, 0), until: at(9, 30)},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			since := at(0, 20)
			query, err := NewQuery("w", QueryInput{Since: &since}, testCase.now)
			if err != nil || !query.Since.Equal(testCase.since) || !query.Until.Equal(testCase.until) {
				test.Errorf("%v から %v のはずが %+v でした(%v)", testCase.since, testCase.until, query, err)
			}
		})
	}
}
