package model

import (
	"errors"
	"time"
)

// maxFutureSkew は、コンテナの時刻が受け取った時刻より先でもよい範囲。これより先は、時計の狂いとみなす。
const maxFutureSkew = 24 * time.Hour

// ErrInvalidRetention は、保存期間が 1 日未満のときのエラー。
var ErrInvalidRetention = errors.New("保存期間は 1 日以上にしてください")

// Retention は、ログの保存期間。全体で1つ(dev-docs/concepts.md の「ログ」)。
type Retention struct {
	days int
}

// NewRetention は保存期間(日)を作る。0 以下は、すべてのログがすぐ消えるので断る。
func NewRetention(days int) (Retention, error) {
	if days < 1 {
		return Retention{}, ErrInvalidRetention
	}
	return Retention{days: days}, nil
}

// Days は保存期間(日)を返す。
func (retention Retention) Days() int {
	return retention.days
}

// Cutoff は、これより古いログは保存しない、という時刻を返す。
func (retention Retention) Cutoff(now time.Time) time.Time {
	return now.AddDate(0, 0, -retention.days)
}

// Expired は、その日の全部が保存期間より古いか(パーティションを丸ごと捨ててよいか)を返す。
// 一部でも期間の中に入る日は、まだ消さない。
func (retention Retention) Expired(day Day, now time.Time) bool {
	return !day.End().After(retention.Cutoff(now))
}

// Keeps は、その日のパーティションを、いま作ってよい(保存期間の中で、受け付ける時刻より先ではない)かを返す。
// 期間を過ぎた日の行が来ても、捨てるはずのパーティションを作り直さないための確認。
func (retention Retention) Keeps(day Day, now time.Time) bool {
	return !retention.Expired(day, now) && !day.Start().After(now.Add(maxFutureSkew))
}

// MissingDays は、書く行の時刻の日のうち、いま作ってよい日(保存期間の中)を、重複なしで返す。
// 期間を過ぎた日を作ると、捨てたはずのパーティションが戻ってしまうため、ここで除く。
func (retention Retention) MissingDays(moments []time.Time, now time.Time) []Day {
	seen := map[Day]bool{}
	var days []Day
	for _, moment := range moments {
		day := NewDay(moment)
		if seen[day] || !retention.Keeps(day, now) {
			continue
		}
		seen[day] = true
		days = append(days, day)
	}
	return days
}
