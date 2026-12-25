// Package service は、使用量を集めて書く手順と、まとめて片付ける手順を持つ。
package service

import (
	"context"
	"errors"
	"time"

	"github.com/launchs-org/watcher/usage/model"
)

// UsageSource は、動いているすべての Instance の、今の使用量を読む。
// 実行環境を替えるときは、これを満たすものを作って差し替える。一部だけ読めなかったときは、読めた分とエラーの両方を返す。
type UsageSource interface {
	ReadUsage(ctx context.Context) ([]model.Reading, error)
}

// SampleStore は、使用量を書く(repository が満たす)。
type SampleStore interface {
	// InsertSamples は、まとめて書く。もうあるものと、Workload の行が無いものは、何もしない。
	InsertSamples(ctx context.Context, samples []model.Sample) error
}

// CollectStep は、使用量を集めて書く仕事(shared/service の Step)。
type CollectStep struct {
	source UsageSource
	store  SampleStore
	now    func() time.Time
	last   map[model.Key]model.Reading // 前の読み取り。リーダーが替わると空から始まり、最初の 1 回は書かない
}

// NewCollectStep は CollectStep を作る。
func NewCollectStep(source UsageSource, store SampleStore, now func() time.Time) *CollectStep {
	return &CollectStep{source: source, store: store, now: now, last: map[model.Key]model.Reading{}}
}

// Name はログと区間に出す、仕事の名前。
func (step *CollectStep) Name() string {
	return "usage"
}

// Run は、1 回読み、前の読み取りから値が新しくなった Instance の使用量を書く。
// 一部のノードが読めなくても、読めた分は書いてから、エラーを返す。
func (step *CollectStep) Run(ctx context.Context) error {
	readings, readErr := step.source.ReadUsage(ctx)
	var samples []model.Sample
	var written []model.Reading // 書けたら、次に比べる相手にする読み取り
	for _, reading := range readings {
		before, known := step.last[reading.Key()]
		if known && !reading.At.After(before.At) {
			continue // 測り直されていない。前の読み取りを残し、次に測られたときに比べる
		}
		if known {
			if sample, ok := reading.Since(before); ok {
				samples, written = append(samples, sample), append(written, reading)
				continue
			}
		}
		step.last[reading.Key()] = reading
	}
	defer step.forget()
	if len(samples) == 0 {
		return readErr
	}
	if err := step.store.InsertSamples(ctx, samples); err != nil {
		// 比べる相手を進めない。次の回の差に、書けなかった間の分も入るようにするため
		return errors.Join(readErr, err)
	}
	for _, reading := range written {
		step.last[reading.Key()] = reading
	}
	return readErr
}

// forget は、いなくなった Instance の読み取りを捨てる。溜まり続けないようにするため。
func (step *CollectStep) forget() {
	now := step.now()
	for key, reading := range step.last {
		if reading.Stale(now) {
			delete(step.last, key)
		}
	}
}
