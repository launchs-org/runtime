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
	// minStep は、そのままの値から作るときの、点の間隔の下限。実行環境が測り直すのは 10 〜 20 秒ごとなので、細かくしても増えない。
	minStep = 10 * time.Second
	// sampleWindow は、そのままの値が残っている長さ(watcher が 24 時間は残す)。これより前からの範囲は、1 分ごとのまとめから作る。
	sampleWindow = 24 * time.Hour
	// maxStep は、点の間隔の上限。
	maxStep = 24 * time.Hour
)

// Query は、使用量のグラフの条件。
type Query struct {
	WorkloadID sharedmodel.WorkloadID
	Since      time.Time // 含む
	Until      time.Time // 含まない
	Step       time.Duration
	Minutes    bool // 1 分ごとのまとめから作るか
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
	query.Minutes = query.Since.Before(now.Add(-sampleWindow))
	smallest := minStep
	if query.Minutes {
		smallest = time.Minute
	}
	query.Step = fittingStep(length, smallest)
	if input.StepSeconds != nil {
		// 秒のまま範囲を確かめてから時間に直す(大きすぎる値で、桁があふれないように)
		if problem := rule.Range(*input.StepSeconds, int(smallest/time.Second), int(maxStep/time.Second)); problem != "" {
			return Query{}, rule.NewInputError("step", "この範囲では "+problem)
		}
		query.Step = time.Duration(*input.StepSeconds) * time.Second
	}
	if length > query.Step*maxPoints {
		return Query{}, rule.NewInputError("step", fmt.Sprintf("点の数が %d を超えます。step を大きくするか、範囲を短くしてください", maxPoints))
	}
	return query, nil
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

// Point は、グラフの 1 つの点。値は、その間に動いていた Instance の合計。
type Point struct {
	Time          time.Time // 間隔の始まり
	Instances     int       // 値のあった Instance の数
	CPUMicrosAvg  int64     // 1 コアの 100 万分の 1 が 1
	CPUMicrosMax  int64
	MemoryAvg     int64 // バイト
	MemoryMax     int64
	ReceivedBytes *int64 // 間の通信量。測れなければ nil
	SentBytes     *int64
}

// Limit は、Instance 1 つの上限(今の版の Spec の値)。
type Limit struct {
	CPUMillis int
	MemoryMiB int
}

// Usage は、使用量のグラフ。
type Usage struct {
	Query  Query
	Limit  Limit
	Points []Point // 古い順。値の無い間の点は入れない
}
