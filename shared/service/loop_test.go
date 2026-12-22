package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/launchs-org/shared/model"
)

// fakeIdentifier は、決めた ID かエラーを返す、クラスタの ID の取得の偽物。
type fakeIdentifier struct {
	uid string
	err error
}

// ClusterUID は、決めた ID とエラーを返す。
func (fake fakeIdentifier) ClusterUID(context.Context) (string, error) {
	return fake.uid, fake.err
}

// fakeVerifier は、決めたエラーを返す、クラスタの確認の偽物。
type fakeVerifier struct {
	err error
}

// Verify は、決めたエラーを返す。
func (fake fakeVerifier) Verify(context.Context, string) error {
	return fake.err
}

// countingStep は呼ばれた回数を数え、決めたエラーを返す。
type countingStep struct {
	name  string
	calls atomic.Int32
	err   error
}

// Name は、決めた名前を返す。
func (step *countingStep) Name() string { return step.name }

// Run は、呼ばれた回数を数えて、決めたエラーを返す。
func (step *countingStep) Run(context.Context) error {
	step.calls.Add(1)
	return step.err
}

// TestLoop_RunStopsWhenClusterDiffers は、DB のクラスタと違うときに、仕事をせずにエラーを返すことを確かめる。
func TestLoop_RunStopsWhenClusterDiffers(test *testing.T) {
	step := &countingStep{name: "tenant"}
	loop := NewLoop("worker", fakeIdentifier{uid: "uid-b"}, fakeVerifier{err: model.ErrClusterMismatch}, []Step{step}, time.Millisecond)

	err := loop.Run(context.Background())
	if !errors.Is(err, model.ErrClusterMismatch) {
		test.Fatalf("ErrClusterMismatch が返るはずが %v でした", err)
	}
	if step.calls.Load() != 0 {
		test.Error("クラスタが違うのに仕事をしました")
	}
}

// TestLoop_RunStopsWhenClusterIDIsUnavailable は、クラスタの ID が取れないときに、仕事をせずにエラーを返すことを確かめる。
func TestLoop_RunStopsWhenClusterIDIsUnavailable(test *testing.T) {
	step := &countingStep{name: "tenant"}
	loop := NewLoop("worker", fakeIdentifier{err: errors.New("接続できない")}, fakeVerifier{}, []Step{step}, time.Millisecond)
	if err := loop.Run(context.Background()); err == nil {
		test.Fatal("エラーが返るはずが nil でした")
	}
	if step.calls.Load() != 0 {
		test.Error("クラスタを確かめられないのに仕事をしました")
	}
}

// TestLoop_RunRepeatsStepsAndContinuesAfterFailure は、仕事を間隔ごとに繰り返し、1つが失敗しても残りを続け、止めたら nil で戻ることを確かめる。
func TestLoop_RunRepeatsStepsAndContinuesAfterFailure(test *testing.T) {
	failing := &countingStep{name: "failing", err: errors.New("一時的な失敗")}
	healthy := &countingStep{name: "healthy"}
	loop := NewLoop("worker", fakeIdentifier{uid: "uid-a"}, fakeVerifier{}, []Step{failing, healthy}, 5*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- loop.Run(ctx) }()

	// 前の Step が失敗しても、後ろの Step は動き、間隔ごとに繰り返す
	deadline := time.Now().Add(5 * time.Second)
	for healthy.calls.Load() < 3 {
		if time.Now().After(deadline) {
			test.Fatalf("仕事が繰り返されません(失敗する仕事 %d 回、もう1つ %d 回)", failing.calls.Load(), healthy.calls.Load())
		}
		time.Sleep(time.Millisecond)
	}

	// リーダーでなくなったら(context が終わったら)、エラーなしで戻る
	cancel()
	select {
	case err := <-done:
		if err != nil {
			test.Errorf("止めたときは nil のはずが %v でした", err)
		}
	case <-time.After(5 * time.Second):
		test.Fatal("止めても戻りません")
	}
}

// cancelingStep は、1回呼ばれたら、リーダーの間だけ有効な context を取り消す仕事。
type cancelingStep struct {
	cancel context.CancelFunc
	calls  atomic.Int32
}

// Name は、決めた名前を返す。
func (step *cancelingStep) Name() string { return "canceling" }

// Run は、呼ばれた回数を数えて、context を取り消す。
func (step *cancelingStep) Run(context.Context) error {
	step.calls.Add(1)
	step.cancel()
	return nil
}

// TestLoop_RunSkipsClusterCheckWithoutIdentifier は、クラスタの確認が無い(nil)なら、確認せずに仕事を1回以上することを確かめる。
func TestLoop_RunSkipsClusterCheckWithoutIdentifier(test *testing.T) {
	ctx, cancel := context.WithCancel(test.Context())
	step := &cancelingStep{cancel: cancel}
	loop := NewLoop("worker", nil, nil, []Step{step}, time.Hour)

	if err := loop.Run(ctx); err != nil {
		test.Fatalf("クラスタの確認が無いのに失敗しました: %v", err)
	}
	if step.calls.Load() != 1 {
		test.Errorf("仕事が 1 回走るはずが %d 回でした", step.calls.Load())
	}
}
