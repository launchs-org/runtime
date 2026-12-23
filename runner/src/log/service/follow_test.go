package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"go.opentelemetry.io/otel/metric/noop"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/log/model"
)

// fakeTail は、決めた結果を順に返す LogTail の偽物。使い切ったら、最後の結果の行を除いたものを返し続ける。
type fakeTail struct {
	batches []model.LogBatch
	afters  []model.LogPosition
	err     error
}

// Horizon は 100 を返す。
func (fake *fakeTail) Horizon(context.Context) (uint64, error) { return 100, nil }

// ReadAfter は位置を記録して、次の結果を返す。
func (fake *fakeTail) ReadAfter(_ context.Context, _ model.LogQuery, after model.LogPosition) (model.LogBatch, error) {
	fake.afters = append(fake.afters, after)
	if len(fake.batches) == 0 {
		return model.LogBatch{Horizon: 200, Alive: false}, fake.err
	}
	batch := fake.batches[0]
	fake.batches = fake.batches[1:]
	return batch, nil
}

// fakeSink は、送られたものを記録する。
type fakeSink struct {
	positions []model.LogPosition
	entries   []string
	err       error
}

// Position は位置を記録する。
func (fake *fakeSink) Position(position model.LogPosition) error {
	fake.positions = append(fake.positions, position)
	return fake.err
}

// Entries は本文を記録する。
func (fake *fakeSink) Entries(entries []model.LogEntry) error {
	for _, entry := range entries {
		fake.entries = append(fake.entries, entry.Message)
	}
	return fake.err
}

// newFollowService は、短い間隔の LogFollowService を作る。
func newFollowService(test *testing.T, tail LogTail, workloads LogWorkloadReader, limit int) *LogFollowService {
	test.Helper()
	metrics, err := NewFollowMetrics(noop.NewMeterProvider().Meter("test"))
	if err != nil {
		test.Fatal(err)
	}
	return NewLogFollowService(LogFollowSettings{
		Tail: tail, Workloads: workloads, Metrics: metrics, Max: limit, Now: time.Now,
		Timing: FollowTiming{Poll: time.Millisecond, Keepalive: time.Hour, Linger: 5 * time.Millisecond},
	})
}

// TestLogFollowService_Follow は、始まりの位置、位置の進め方、Workload が消えた後の閉じ方を確かめる。
func TestLogFollowService_Follow(test *testing.T) {
	resume := model.LogPosition{Xid: 50, ID: 3}
	cases := []struct {
		name  string
		input model.LogQueryInput
		last  string
		start model.LogPosition
	}{
		{name: "指定が無ければ今から", start: model.LogPosition{Xid: 100}},
		{name: "since があれば最初から", input: model.LogQueryInput{Since: "2026-12-19T00:00:00Z"}, start: model.LogPosition{}},
		{name: "Last-Event-ID があればその次から", input: model.LogQueryInput{Since: "2026-12-19T00:00:00Z"}, last: resume.Encode(), start: resume},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			tail := &fakeTail{batches: []model.LogBatch{
				{Entries: []model.LogEntry{{Message: "a", Xid: 120, ID: 1}}, Horizon: 130, Full: true, Alive: true},
				{Entries: []model.LogEntry{{Message: "b", Xid: 125, ID: 2}}, Horizon: 150, Alive: true},
			}}
			sink := &fakeSink{}
			svc := newFollowService(test, tail, &fakeLogWorkloads{}, 1)
			if err := svc.Follow(test.Context(), "w-1", testCase.input, testCase.last, sink); err != nil {
				test.Fatal(err)
			}
			if !slices.Equal(sink.entries, []string{"a", "b"}) || sink.positions[0] != testCase.start {
				test.Errorf("a、b と始まり %+v のはずが %v、%+v でした", testCase.start, sink.entries, sink.positions)
			}
			// 残りがある回は最後の行まで、読み切った回は番号の境まで進む
			want := []model.LogPosition{testCase.start, {Xid: 120, ID: 1}, {Xid: 150}}
			if !slices.Equal(tail.afters[:3], want) {
				test.Errorf("読んだ位置が %+v のはずが %+v でした", want, tail.afters[:3])
			}
			// 閉じる前に、今の位置を送る
			if last := sink.positions[len(sink.positions)-1]; last != (model.LogPosition{Xid: 200}) {
				test.Errorf("閉じる前の位置が 200 のはずが %+v でした", last)
			}
		})
	}
}

// TestLogFollowService_FollowErrors は、始める前の失敗、上限、途中の失敗、停止を確かめる。
func TestLogFollowService_FollowErrors(test *testing.T) {
	alive := func() *fakeTail {
		batches := make([]model.LogBatch, 100000)
		for index := range batches {
			batches[index] = model.LogBatch{Alive: true}
		}
		return &fakeTail{batches: batches}
	}

	svc := newFollowService(test, alive(), &fakeLogWorkloads{err: rule.ErrWorkloadNotFound}, 1)
	if err := svc.Follow(test.Context(), "w", model.LogQueryInput{}, "", &fakeSink{}); !errors.Is(err, rule.ErrWorkloadNotFound) {
		test.Errorf("ErrWorkloadNotFound のはずが %v でした", err)
	}
	if err := svc.Follow(test.Context(), "w", model.LogQueryInput{Cursor: "x"}, "", &fakeSink{}); err == nil {
		test.Error("cursor は断るはずが成功しました")
	}

	svc = newFollowService(test, alive(), &fakeLogWorkloads{}, 0)
	if err := svc.Follow(test.Context(), "w", model.LogQueryInput{}, "", &fakeSink{}); !errors.Is(err, model.ErrTooManyLogFollows) {
		test.Errorf("ErrTooManyLogFollows のはずが %v でした", err)
	}

	failure := errors.New("DB の失敗")
	svc = newFollowService(test, &fakeTail{err: failure}, &fakeLogWorkloads{}, 1)
	for range 2 { // 2回目も同じ失敗なら、枠を返せている
		if err := svc.Follow(test.Context(), "w", model.LogQueryInput{}, "", &fakeSink{}); !errors.Is(err, failure) {
			test.Errorf("DB の失敗のはずが %v でした", err)
		}
	}

	// runner の停止と、相手の切断は、エラーにしない
	svc = newFollowService(test, alive(), &fakeLogWorkloads{}, 1)
	svc.Close()
	svc.Close()
	if err := svc.Follow(test.Context(), "w", model.LogQueryInput{}, "", &fakeSink{}); err != nil {
		test.Errorf("停止は nil のはずが %v でした", err)
	}
	ctx, cancel := context.WithCancel(test.Context())
	cancel()
	svc = newFollowService(test, alive(), &fakeLogWorkloads{}, 1)
	if err := svc.Follow(ctx, "w", model.LogQueryInput{}, "", &fakeSink{err: errors.New("切れた")}); err != nil {
		test.Errorf("切断は nil のはずが %v でした", err)
	}
}
