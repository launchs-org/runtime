package service

import (
	"context"
	"errors"
	"testing"
	"time"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

// fakeHistoryStore は、書いた終了と、消した条件を記録する偽物。
type fakeHistoryStore struct {
	failOn   string // この Instance は書けない
	recorded []string
	pruned   []time.Time
	pruneErr error
}

// RecordExit は、書いた Instance を記録する。
func (fake *fakeHistoryStore) RecordExit(_ context.Context, exit model.InstanceExit) error {
	if exit.Instance == fake.failOn {
		return errors.New("書けません")
	}
	fake.recorded = append(fake.recorded, exit.Instance)
	return nil
}

// Prune は、消す境の時刻を記録する。
func (fake *fakeHistoryStore) Prune(_ context.Context, before time.Time, _ int) error {
	fake.pruned = append(fake.pruned, before)
	return fake.pruneErr
}

// fakeExitSource は、決めた終了を渡し、済んだものを記録する偽物。
type fakeExitSource struct {
	exits []model.InstanceExit
	done  []string
}

// Pending は、決めた終了を返す。
func (fake *fakeExitSource) Pending(int) []model.InstanceExit { return fake.exits }

// Done は、済んだ Instance を記録する。
func (fake *fakeExitSource) Done(exit model.InstanceExit) {
	fake.done = append(fake.done, exit.Instance)
}

// TestInstanceExitStep_Run は、1件書けなくても残りを書き、書けたものだけを済みにすることを確かめる。
func TestInstanceExitStep_Run(test *testing.T) {
	store := &fakeHistoryStore{failOn: "one"}
	source := &fakeExitSource{exits: []model.InstanceExit{{Instance: "one"}, {Instance: "two"}}}
	step := NewInstanceExitStep(store, source)
	if err := step.Run(test.Context()); err == nil || step.Name() != "instance_exit" {
		test.Errorf("書けなかった失敗を返すはずが %v でした", err)
	}
	if len(store.recorded) != 1 || len(source.done) != 1 || source.done[0] != "two" {
		test.Errorf("two だけが済むはずが、書いた %v、済み %v でした", store.recorded, source.done)
	}
}

// TestHistoryCleanupStep_Run は、間隔ごとに保存期間より古いものを消し、失敗したら次の回でやり直すことを確かめる。
func TestHistoryCleanupStep_Run(test *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	store := &fakeHistoryStore{pruneErr: errors.New("消せません")}
	step := NewHistoryCleanupStep(store, 24*time.Hour, func() time.Time { return now })
	if err := step.Run(test.Context()); err == nil || step.Name() != "history_cleanup" {
		test.Errorf("失敗を返すはずが %v でした", err)
	}
	store.pruneErr = nil
	for range 2 { // 1回目はやり直しで動き、2回目は間隔の中なので動かない
		if err := step.Run(test.Context()); err != nil {
			test.Fatal(err)
		}
	}
	if len(store.pruned) != 2 || !store.pruned[1].Equal(now.Add(-24*time.Hour)) {
		test.Errorf("失敗の後に 1 回だけやり直すはずが %v でした", store.pruned)
	}
	now = now.Add(historyCleanupInterval)
	if err := step.Run(test.Context()); err != nil || len(store.pruned) != 3 {
		test.Errorf("間隔が過ぎれば動くはずが %v、%v でした", store.pruned, err)
	}
}

// TestWorkloadStep_Event は、状態を書くときに、履歴の1件も一緒に渡すことを確かめる。
func TestWorkloadStep_Event(test *testing.T) {
	id := sharedmodel.WorkloadID("w-1")
	store := &fakeWorkloadStore{workloads: []model.Workload{{ID: id, TenantReady: true, Generation: 1, Count: 1, SpecVersion: 1}}}
	observer := &fakeWorkloadObserver{observations: map[sharedmodel.WorkloadID]model.WorkloadObservation{id: {}}}
	if err := NewWorkloadStep(store, observer, fixedNow()).Run(test.Context()); err != nil {
		test.Fatal(err)
	}
	if len(store.events) != 1 || store.events[0] == nil || store.events[0].Status != model.WorkloadProgressing || !store.events[0].At.Equal(fixedNow()()) {
		test.Errorf("progressing の履歴が 1 件のはずが %+v でした", store.events)
	}
}
