package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/watcher/usage/model"
)

// errNode は、一部のノードが読めなかったことを表す、テストのエラー。
var errNode = errors.New("ノードが応えない")

// fakeSource は、呼ばれるたびに、決めた読み取りを順に返す UsageSource の偽物。Kubernetes は使わない。
type fakeSource struct {
	rounds [][]model.Reading
	err    error
}

func (fake *fakeSource) ReadUsage(context.Context) ([]model.Reading, error) {
	round := fake.rounds[0]
	fake.rounds = fake.rounds[1:]
	return round, fake.err
}

// fakeStore は、書かれたものと、まとめた範囲を記録する偽物。
type fakeStore struct {
	samples  []model.Sample
	ranges   [][2]time.Time
	pruned   [2]time.Time
	failures int // 残りの回数だけ、書き込みかまとめを失敗させる
}

func (fake *fakeStore) InsertSamples(_ context.Context, samples []model.Sample) error {
	if fake.failures > 0 {
		fake.failures--
		return errNode
	}
	fake.samples = append(fake.samples, samples...)
	return nil
}

func (fake *fakeStore) Compact(_ context.Context, from, until time.Time) error {
	if fake.failures > 0 {
		fake.failures--
		return errNode
	}
	fake.ranges = append(fake.ranges, [2]time.Time{from, until})
	return nil
}

func (fake *fakeStore) Prune(_ context.Context, samplesBefore, minutesBefore time.Time) error {
	fake.pruned = [2]time.Time{samplesBefore, minutesBefore}
	return nil
}

// TestCollectStep_Run は、測り直された Instance の分だけを書き、一部が読めなくても、読めた分を書くことを確かめる。
func TestCollectStep_Run(test *testing.T) {
	at := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	reading := func(instance string, seconds, cpuSeconds int) model.Reading {
		return model.Reading{WorkloadID: "w", Instance: instance, At: at.Add(time.Duration(seconds) * time.Second), CPUNanos: uint64(cpuSeconds) * 1e9}
	}
	source := &fakeSource{err: errNode, rounds: [][]model.Reading{
		{reading("a", 0, 0)},                          // 最初は比べる相手が無い
		{reading("a", 0, 0)},                          // 測り直されていない
		{reading("a", 10, 5), reading("b", 9, 0)},     // a だけ書ける。b は増えたばかり
		{reading("b", 19, 10)},                        // a は消えた
		{reading("a", 700, 6), reading("b", 700, 11)}, // 長く空いたので、どちらも書かない
	}}
	store, now := &fakeStore{}, at
	step := NewCollectStep(source, store, func() time.Time { return now })
	for range 5 {
		if len(source.rounds) == 1 {
			now = at.Add(700 * time.Second)
		}
		if err := step.Run(test.Context()); !errors.Is(err, errNode) {
			test.Fatalf("読めなかったノードがあることを返すはずが %v でした", err)
		}
	}
	if len(store.samples) != 2 || store.samples[0].Instance != "a" || store.samples[0].CPUMicros != 500_000 ||
		store.samples[1].Instance != "b" || store.samples[1].CPUMicros != 1_000_000 {
		test.Fatalf("a と b を 1 つずつ書くはずが %+v でした", store.samples)
	}

	source.rounds, now = [][]model.Reading{nil}, at.Add(time.Hour)
	_ = step.Run(test.Context()) // 読めなかったノードのエラーは、上で確かめた
	if len(step.last) != 0 {
		test.Errorf("いなくなった Instance の読み取りが残っています: %v", step.last)
	}
}

// TestCollectStep_RunAfterFailure は、書けなかった間の使用量を、次の回にまとめて書くことを確かめる。
func TestCollectStep_RunAfterFailure(test *testing.T) {
	at := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	source := &fakeSource{}
	for index := range 3 {
		source.rounds = append(source.rounds, []model.Reading{{
			WorkloadID: "w", Instance: "a", At: at.Add(time.Duration(index) * 10 * time.Second), Network: &model.Counters{ReceivedBytes: uint64(index) * 100},
		}})
	}
	store := &fakeStore{failures: 1}
	step := NewCollectStep(source, store, func() time.Time { return at })
	if err := step.Run(test.Context()); err != nil {
		test.Fatal(err)
	}
	if err := step.Run(test.Context()); !errors.Is(err, errNode) {
		test.Fatalf("書き込みの失敗を返すはずが %v でした", err)
	}
	if err := step.Run(test.Context()); err != nil {
		test.Fatal(err)
	}
	if len(store.samples) != 1 || *store.samples[0].ReceivedBytes != 200 {
		test.Errorf("2 回分の 200 を書くはずが %+v でした", store.samples)
	}
}

// TestCompactStep_Run は、最初は残っている分を全部、次からは続きだけをまとめ、失敗したらやり直すことを確かめる。
func TestCompactStep_Run(test *testing.T) {
	start := time.Date(2026, 12, 25, 12, 0, 30, 0, time.UTC)
	store, now := &fakeStore{failures: 1}, start
	step := NewCompactStep(store, 7*24*time.Hour, func() time.Time { return now })
	if err := step.Run(test.Context()); !errors.Is(err, errNode) {
		test.Fatalf("まとめの失敗を返すはずが %v でした", err)
	}
	for _, after := range []time.Duration{0, 30 * time.Second, time.Minute} { // 2 つ目は、間隔が過ぎていないので何もしない
		now = start.Add(after)
		if err := step.Run(test.Context()); err != nil {
			test.Fatal(err)
		}
	}
	minute := start.Truncate(time.Minute)
	want := [][2]time.Time{{minute.Add(-24 * time.Hour), minute}, {minute.Add(-5 * time.Minute), minute.Add(time.Minute)}}
	if len(store.ranges) != len(want) || store.ranges[0] != want[0] || store.ranges[1] != want[1] {
		test.Errorf("まとめる範囲は %v のはずが %v でした", want, store.ranges)
	}
	// まとめる範囲より先にそのままの値を消すと、欠けた値でまとめ直してしまう
	if !store.pruned[0].Before(now.Add(-24*time.Hour)) || !store.pruned[1].Equal(now.Add(-7*24*time.Hour)) {
		test.Errorf("消す範囲が違います: %v", store.pruned)
	}
}
