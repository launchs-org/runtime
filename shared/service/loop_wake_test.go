package service

import (
	"context"
	"testing"
	"time"
)

// waitCalls は、step が want 回動くまで待つ。
func waitCalls(test *testing.T, step *countingStep, want int32) {
	test.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for step.calls.Load() < want {
		if time.Now().After(deadline) {
			test.Fatalf("%d 回動くはずが %d 回でした", want, step.calls.Load())
		}
		time.Sleep(time.Millisecond)
	}
}

// TestLoop_WakeOn は、間隔を待たずに合図で動き、待っている間でも止められることを確かめる。
func TestLoop_WakeOn(test *testing.T) {
	step := &countingStep{name: "workload"}
	wake := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(test.Context())
	defer cancel()
	finished := make(chan error, 1)
	// 間隔は、テストの間に来ない長さにする
	loop := NewLoop("worker", nil, nil, []Step{step}, time.Hour).WakeOn(wake)
	go func() { finished <- loop.Run(ctx) }()

	waitCalls(test, step, 1)
	wake <- struct{}{}
	waitCalls(test, step, 2)
	wake <- struct{}{}
	cancel()
	select {
	case err := <-finished:
		if err != nil {
			test.Errorf("止めたときはエラーにしないはずが %v でした", err)
		}
	case <-time.After(10 * time.Second):
		test.Fatal("止まるはずが止まりません")
	}
}
