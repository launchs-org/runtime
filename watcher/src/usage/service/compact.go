package service

import (
	"context"
	"time"
)

const (
	// compactInterval は、まとめる間隔。
	compactInterval = time.Minute
	// compactOverlap は、前にまとめた所から、さかのぼってまとめ直す長さ。遅れて届いた値を拾うため。
	compactOverlap = 5 * time.Minute
	// sampleWindow は、そのままの値で見せる長さ。
	sampleWindow = 24 * time.Hour
	// sampleMargin は、そのままの値を、見せる長さより余分に残す長さ。
	// 端の 1 分が欠けた状態でまとめ直して、前にまとめた正しい値を壊さないため。
	sampleMargin = time.Hour
)

// UsageCompactor は、使用量をまとめて、古いものを消す(repository が満たす)。
type UsageCompactor interface {
	// Compact は、from 以上 until 未満のそのままの値を、1 分ごとにまとめる。何度呼んでも同じ結果になる。
	Compact(ctx context.Context, from, until time.Time) error
	// Prune は、samplesBefore より古いそのままの値と、minutesBefore より古いまとめを消す。
	Prune(ctx context.Context, samplesBefore, minutesBefore time.Time) error
}

// CompactStep は、使用量を 1 分ごとにまとめ、古いものを消す仕事(shared/service の Step)。
type CompactStep struct {
	store     UsageCompactor
	retention time.Duration // まとめを残す期間
	now       func() time.Time
	next      time.Time // 次にまとめる時刻
	compacted time.Time // ここまではまとめた。始めは分からないので、残っている分を全部まとめる
}

// NewCompactStep は CompactStep を作る。
func NewCompactStep(store UsageCompactor, retention time.Duration, now func() time.Time) *CompactStep {
	return &CompactStep{store: store, retention: retention, now: now}
}

// Name はログと区間に出す、仕事の名前。
func (step *CompactStep) Name() string {
	return "usage_compact"
}

// Run は、間隔が過ぎていれば、終わった分をまとめ、古いものを消す。失敗したら、次の回でやり直す。
func (step *CompactStep) Run(ctx context.Context) error {
	now := step.now()
	if now.Before(step.next) {
		return nil
	}
	until := now.Truncate(time.Minute)
	from := until.Add(-sampleWindow)
	if resumed := step.compacted.Add(-compactOverlap); resumed.After(from) {
		from = resumed
	}
	if err := step.store.Compact(ctx, from, until); err != nil {
		return err
	}
	step.compacted = until
	if err := step.store.Prune(ctx, now.Add(-sampleWindow-sampleMargin), now.Add(-step.retention)); err != nil {
		return err
	}
	step.next = now.Add(compactInterval)
	return nil
}
