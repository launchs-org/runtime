package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/launchs-org/shared/model"
)

// workloadChange は、id の Workload を見直す印を作る。
func workloadChange(id string) model.Change {
	return model.Change{Kind: model.ChangeWorkload, ID: id}
}

// TestQueue_Take は、届いた順に渡し、待っている間の同じものを1つにまとめ、取り出した後のものはもう一度積むことを確かめる。
func TestQueue_Take(test *testing.T) {
	queue := NewQueue()
	queue.Add(workloadChange("early"))
	if _, ok := queue.Take(); ok {
		test.Error("Open する前のものは捨てるはずです")
	}
	queue.Open()
	for _, id := range []string{"one", "two", "one"} {
		queue.Add(workloadChange(id))
	}
	for _, want := range []string{"one", "two"} {
		select {
		case <-queue.Ready():
		default:
			test.Fatal("取り出せるものがある合図が届くはずです")
		}
		if change, ok := queue.Take(); !ok || change != workloadChange(want) {
			test.Fatalf("%s のはずが %v でした", want, change)
		}
	}
	queue.Add(workloadChange("one"))
	if change, ok := queue.Take(); !ok || change != workloadChange("one") {
		test.Errorf("取り出した後にまた変わったものは、もう一度渡すはずが %v でした", change)
	}
	queue.Add(workloadChange("left"))
	queue.Close()
	if _, ok := queue.Take(); ok {
		test.Error("Close したら空になるはずです")
	}
}

// recordingStep は、全部の見直しと、1つだけの見直しを記録する Step の偽物。
type recordingStep struct {
	countingStep
	mutex   sync.Mutex
	changes []model.Change
	during  func() // 1つ目を見直している間に呼ぶ
}

// RunFor は、渡されたものを記録する。
func (step *recordingStep) RunFor(_ context.Context, change model.Change) error {
	step.mutex.Lock()
	defer step.mutex.Unlock()
	step.changes = append(step.changes, change)
	if len(step.changes) == 1 && step.during != nil {
		step.during()
	}
	return nil
}

// count は、1つだけの見直しの回数を返す。
func (step *recordingStep) count() int {
	step.mutex.Lock()
	defer step.mutex.Unlock()
	return len(step.changes)
}

// waitUntil は、condition が真になるまで待つ。
func waitUntil(test *testing.T, description string, condition func() bool) {
	test.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			test.Fatalf("待っても満たされません: %s", description)
		}
		time.Sleep(time.Millisecond)
	}
}

// TestLoop_Watch は、始めに全部を見直し、その後は変わった1つだけを間隔を待たずに見直し、
// 見直している間の変化を落とさず、途中で止めて始め直しても、また全部の見直しから始まることを確かめる。
func TestLoop_Watch(test *testing.T) {
	queue := NewQueue()
	step := &recordingStep{countingStep: countingStep{name: "workload"}}
	step.during = func() { queue.Add(workloadChange("one")) }
	// 1つだけの見直しができない Step は、間隔ごとの見直しだけで動く
	whole := &countingStep{name: "cleanup"}
	// 間隔は、テストの間に来ない長さにする
	loop := NewLoop("worker", nil, nil, []Step{step, whole}, time.Hour).Watch(queue)

	for round := int32(1); round <= 2; round++ {
		ctx, cancel := context.WithCancel(test.Context())
		finished := make(chan error, 1)
		go func() { finished <- loop.Run(ctx) }()
		waitUntil(test, "全部の見直し", func() bool { return whole.calls.Load() == round })
		if round == 1 {
			queue.Add(workloadChange("one"))
			waitUntil(test, "見直している間の変化も含めて 2 回", func() bool { return step.count() == 2 })
		}
		cancel()
		if err := <-finished; err != nil {
			test.Errorf("止めたときはエラーにしないはずが %v でした", err)
		}
		// 止まっている間のものは溜めない。始め直したときに全部を見直すため
		queue.Add(workloadChange("while-stopped"))
	}
	if step.calls.Load() != 2 || step.count() != 2 || whole.calls.Load() != 2 {
		test.Errorf("全部の見直し 2 回と、1つだけの見直し 2 回のはずが %d 回、%d 回でした", step.calls.Load(), step.count())
	}
}
