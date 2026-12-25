package model

import (
	"errors"
	"testing"
	"time"
)

// TestNewRetention は、保存期間が 1 日未満を断ることを確かめる。
func TestRetention_New(test *testing.T) {
	if _, err := NewRetention(0); !errors.Is(err, ErrInvalidRetention) {
		test.Errorf("0 日は断るはずが %v でした", err)
	}
	retention, err := NewRetention(1)
	if err != nil || retention.Days() != 1 {
		test.Errorf("1 日は作れるはずが %v %v でした", retention, err)
	}
}

// TestRetention_Expired は、日の全部が期間より古いときだけ、期限切れになる境界を確かめる。
func TestRetention_Expired(test *testing.T) {
	retention, err := NewRetention(7)
	if err != nil {
		test.Fatal(err)
	}
	// いまは 12/22 12:00。期間の境目は 12/15 12:00 なので、12/14 の日(終わりが 12/15 0:00)は丸ごと古く、12/15 の日は一部が期間の中。
	cases := []struct {
		name string
		day  Day
		want bool
	}{
		{name: "12/14 は丸ごと古いので期限切れ", day: NewDay(time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)), want: true},
		{name: "12/15 は後ろ半分が期間の中なので、まだ消さない", day: NewDay(time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)), want: false},
		{name: "今日は消さない", day: NewDay(testNow()), want: false},
		{name: "先の日は消さない", day: NewDay(testNow()).AddDays(2), want: false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := retention.Expired(testCase.day, testNow()); got != testCase.want {
				test.Errorf("期限切れは %v のはずが %v でした", testCase.want, got)
			}
		})
	}
}

// TestRetention_Keeps は、保存期間の中で、受け付ける時刻より先でない日だけ、作ってよいことを確かめる。
func TestRetention_Keeps(test *testing.T) {
	retention, err := NewRetention(7)
	if err != nil {
		test.Fatal(err)
	}
	cases := []struct {
		name string
		day  Day
		want bool
	}{
		{name: "今日は作ってよい", day: NewDay(testNow()), want: true},
		{name: "明日は作ってよい(1 日先まで受け付けるため)", day: NewDay(testNow()).AddDays(1), want: true},
		{name: "明後日は作らない", day: NewDay(testNow()).AddDays(2), want: false},
		{name: "期限切れの日は作らない", day: NewDay(testNow()).AddDays(-8), want: false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := retention.Keeps(testCase.day, testNow()); got != testCase.want {
				test.Errorf("作ってよいかは %v のはずが %v でした", testCase.want, got)
			}
		})
	}
}

// TestRetention_MissingDays は、作る日が、保存期間の中の日だけで、重複が無いことを確かめる。
// 期間を過ぎた日を作ると、捨てたはずのパーティションが戻ってしまうため(検証は通った行でも、書くまでの間に期間が過ぎる場合に備える)。
func TestRetention_MissingDays(test *testing.T) {
	retention, err := NewRetention(7)
	if err != nil {
		test.Fatal(err)
	}
	today := NewDay(testNow()).Start()
	days := retention.MissingDays([]time.Time{today.Add(time.Hour), today.Add(23 * time.Hour), today.AddDate(0, 0, -12), today.AddDate(0, 0, 3)}, testNow())
	if len(days) != 1 || days[0] != NewDay(testNow()) {
		test.Errorf("今日だけを 1 回作るはずが %v でした", days)
	}
}
