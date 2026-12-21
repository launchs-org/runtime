package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/launchs-org/shared/model"
)

type fakeIdentifier struct {
	uid string
	err error
}

func (fake fakeIdentifier) ClusterUID(context.Context) (string, error) {
	return fake.uid, fake.err
}

type fakeVerifier struct {
	err error
}

func (fake fakeVerifier) Verify(context.Context, string) error {
	return fake.err
}

// countingStep は呼ばれた回数を数え、決めたエラーを返す。
type countingStep struct {
	name  string
	calls atomic.Int32
	err   error
}

func (step *countingStep) Name() string { return step.name }

func (step *countingStep) Run(context.Context) error {
	step.calls.Add(1)
	return step.err
}

func TestLoopStopsWhenClusterDiffers(test *testing.T) {
	step := &countingStep{name: "tenant"}
	loop := NewLoop("reconciler", fakeIdentifier{uid: "uid-b"}, fakeVerifier{err: model.ErrClusterMismatch}, []Step{step}, time.Millisecond)

	err := loop.Run(context.Background())
	if !errors.Is(err, model.ErrClusterMismatch) {
		test.Fatalf("ErrClusterMismatch が返るはずが %v でした", err)
	}
	if step.calls.Load() != 0 {
		test.Error("クラスタが違うのに仕事をしました")
	}
}

func TestLoopStopsWhenClusterIDIsUnavailable(test *testing.T) {
	step := &countingStep{name: "tenant"}
	loop := NewLoop("reconciler", fakeIdentifier{err: errors.New("接続できない")}, fakeVerifier{}, []Step{step}, time.Millisecond)
	if err := loop.Run(context.Background()); err == nil {
		test.Fatal("エラーが返るはずが nil でした")
	}
	if step.calls.Load() != 0 {
		test.Error("クラスタを確かめられないのに仕事をしました")
	}
}

func TestLoopRepeatsStepsAndContinuesAfterFailure(test *testing.T) {
	failing := &countingStep{name: "failing", err: errors.New("一時的な失敗")}
	healthy := &countingStep{name: "healthy"}
	loop := NewLoop("reconciler", fakeIdentifier{uid: "uid-a"}, fakeVerifier{}, []Step{failing, healthy}, 5*time.Millisecond)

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
