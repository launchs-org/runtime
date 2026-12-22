// Package model は logger だけが使うモデルを持つ。複数のサービスで使うものは shared/model に置く。
package model

import (
	"errors"
	"strings"
	"time"
)

// partitionPrefix は、日ごとの子の表の名前の先頭。
const partitionPrefix = "logs_"

// dayLayout は、子の表の名前に入れる日付の書き方。
const dayLayout = "20060102"

// Day は、日ごと(UTC)のパーティションの1日分。
// 子の表の名前と範囲は、必ずこの型(日付だけ)から組み立てる。SQL の識別子は引数で渡せないので、
// 外からの文字列を使わず、日付から作った文字だけを識別子に入れることで、SQL に外の値が混ざらないようにする。
type Day struct {
	start time.Time // その日の 0 時(UTC)
}

// NewDay は、ある時刻が属する日(UTC)を返す。
func NewDay(moment time.Time) Day {
	utc := moment.UTC()
	return Day{start: time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)}
}

// ParsePartitionName は、子の表の名前から日を読む。`logs_YYYYMMDD` の形だけを受け付け、
// それ以外の表(手で作ったものなど)を、期限切れとして捨てないようにする。
func ParsePartitionName(name string) (Day, bool) {
	suffix, found := strings.CutPrefix(name, partitionPrefix)
	if !found {
		return Day{}, false
	}
	parsed, err := time.Parse(dayLayout, suffix)
	// 書き直した結果が同じでなければ、桁が足りない書き方(例: logs_2026122)なので受け付けない
	if err != nil || parsed.Format(dayLayout) != suffix {
		return Day{}, false
	}
	return NewDay(parsed), true
}

// Name は、子の表の名前(logs_YYYYMMDD)を返す。
func (day Day) Name() string {
	return partitionPrefix + day.start.Format(dayLayout)
}

// Start はその日の始まり(含む)を返す。
func (day Day) Start() time.Time {
	return day.start
}

// End はその日の終わり(含まない。次の日の始まり)を返す。
func (day Day) End() time.Time {
	return day.start.AddDate(0, 0, 1)
}

// AddDays は、日数だけ進めた(負なら戻した)日を返す。
func (day Day) AddDays(days int) Day {
	return Day{start: day.start.AddDate(0, 0, days)}
}

// RangeSQL は、子の表を作る文の範囲(FROM と TO の値)を返す。
// 夏時間やセッションの時間帯に影響されないよう、UTC の時刻を、時間帯つきで固定の形で書く。
func (day Day) RangeSQL() (from, to string) {
	const layout = "2006-01-02 15:04:05+00"
	return day.start.Format(layout), day.End().Format(layout)
}

// String は子の表の名前を返す(ログ用)。
func (day Day) String() string {
	return day.Name()
}

// ErrPartitionMissing は、行の日のパーティション(子の表)がまだ無いことを表す。
// 受け取りは、これを受けたら、保存期間の中の日だけ作ってから、もう一度書く。
var ErrPartitionMissing = errors.New("その日のパーティションがありません")
