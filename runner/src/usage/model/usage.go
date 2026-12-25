// Package model は、使用量の値と、グラフの範囲と間隔の決まりを持つ。
package model

import (
	"fmt"
	"time"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

const (
	// defaultRange は、since を省いたときに見せる長さ。
	defaultRange = time.Hour
	// maxPoints は、1 回に返す点の数の上限。
	maxPoints = 500
	// sampleSlot は、そのままの値から作るときの、Instance の値をそろえる枠の長さ。点の間隔は、この倍数にする。
	// 実行環境が測り直すのは 10 〜 25 秒ごとで、Instance ごとにずれている。それより短い枠だと、値の無い Instance が合計から抜ける。
	sampleSlot = 30 * time.Second
	// minuteSlot は、1 分ごとのまとめから作るときの枠の長さ。
	minuteSlot = time.Minute
	// settleTime は、測られた値が保存されるまでの余裕。これより新しい枠は、一部の Instance の値がまだ無いので返さない。
	settleTime = 10 * time.Second
	// sampleWindow は、そのままの値が残っている長さ(watcher が 24 時間は残す)。これより前からの範囲は、1 分ごとのまとめから作る。
	sampleWindow = 24 * time.Hour
	// maxStep は、点の間隔の上限。
	maxStep = 24 * time.Hour
)

// Query は、使用量のグラフの条件。
type Query struct {
	WorkloadID sharedmodel.WorkloadID
	Since      time.Time     // 含む。枠の境目にそろえてある
	Until      time.Time     // 含まない。枠の境目にそろえてある
	Slot       time.Duration // Instance の値をそろえる枠
	Step       time.Duration // 点の間隔。枠の倍数
	Minutes    bool          // 1 分ごとのまとめから作るか
}

// QueryInput は、要求に書かれた条件。省いたものは nil。
type QueryInput struct {
	Since, Until *time.Time
	StepSeconds  *int
}

// NewQuery は、要求の条件を確かめ、省かれたものを補う。間違いは rule.InputError。
func NewQuery(id sharedmodel.WorkloadID, input QueryInput, now time.Time) (Query, error) {
	query := Query{WorkloadID: id, Until: now}
	if input.Until != nil {
		query.Until = *input.Until
	}
	query.Since = query.Until.Add(-defaultRange)
	if input.Since != nil {
		query.Since = *input.Since
	}
	length := query.Until.Sub(query.Since)
	if length <= 0 {
		return Query{}, rule.NewInputError("since", "until より前にしてください")
	}
	query.Slot = sampleSlot
	if query.Since.Before(now.Add(-sampleWindow)) {
		query.Minutes, query.Slot = true, minuteSlot
	}
	query.Step = fittingStep(length, query.Slot)
	if input.StepSeconds != nil {
		// 秒のまま範囲を確かめてから時間に直す(大きすぎる値で、桁があふれないように)
		smallest := int(query.Slot / time.Second)
		if problem := rule.Range(*input.StepSeconds, smallest, int(maxStep/time.Second)); problem != "" {
			return Query{}, rule.NewInputError("step", "この範囲では "+problem)
		}
		if *input.StepSeconds%smallest != 0 {
			return Query{}, rule.NewInputError("step", fmt.Sprintf("この範囲では %d の倍数にしてください", smallest))
		}
		query.Step = time.Duration(*input.StepSeconds) * time.Second
	}
	if length > query.Step*maxPoints {
		return Query{}, rule.NewInputError("step", fmt.Sprintf("点の数が %d を超えます。step を大きくするか、範囲を短くしてください", maxPoints))
	}
	return query.aligned(now), nil
}

// aligned は、範囲を枠の境目にそろえ、まだ値のそろわない枠を除いた条件を返す。
// 途中までの枠を返すと、値のまだ無い Instance の分だけ、合計が少なく見えるため。
func (query Query) aligned(now time.Time) Query {
	if settled := now.Add(-settleTime); query.Until.After(settled) {
		query.Until = settled
	}
	query.Since, query.Until = query.Since.Truncate(query.Slot), query.Until.Truncate(query.Slot)
	return query
}

// fittingStep は、点の数が上限に収まる、切りのよい間隔を選ぶ。
func fittingStep(length, smallest time.Duration) time.Duration {
	for _, step := range []time.Duration{30 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 6 * time.Hour} {
		if step >= smallest && length <= step*maxPoints {
			return step
		}
	}
	return maxStep
}

// Point は、グラフの 1 つの点。値は、同じ枠で動いていた Instance の合計を、枠ごとに出し、その平均と最大を取ったもの。
type Point struct {
	Time          time.Time // 間隔の始まり
	Instances     int       // 同じ枠に値のあった Instance の数の最大
	CPUMicrosAvg  int64     // 1 コアの 100 万分の 1 が 1
	CPUMicrosMax  int64
	MemoryAvg     int64 // バイト
	MemoryMax     int64
	ReceivedBytes *int64 // 間の通信量。測れなければ nil
	SentBytes     *int64
}

// Resources は、Instance 1 つに割り当てた量(今の版の Spec の値)。
type Resources struct {
	CPUMillis int // 確保した量。上限ではないので、使用量がこれを超えることがある
	MemoryMiB int // 上限。超えると落とされる
}

// Usage は、使用量のグラフ。
type Usage struct {
	Query     Query
	Resources Resources
	Points    []Point // 古い順。値の無い間の点は入れない
}
