package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/workload/model"
)

// fakePipelineStore は、呼ばれた書き込みを記録する PipelineStore の偽物。
type fakePipelineStore struct {
	pipelines []model.Pipeline
	calls     []string
	listError error
	failWith  error // 書き込みが返すエラー
}

// ListPipelines は、決めたパイプラインを返す。
func (fake *fakePipelineStore) ListPipelines(context.Context) ([]model.Pipeline, error) {
	return fake.pipelines, fake.listError
}

// CloseStep は、step の状態を記録する。
func (fake *fakePipelineStore) CloseStep(_ context.Context, id sharedmodel.WorkloadID, state model.JobState, _ *model.WorkloadEvent) error {
	fake.calls = append(fake.calls, "close "+id.String()+" "+state.Status)
	return fake.failWith
}

// FinishPipeline は、パイプラインの状態を記録する。
func (fake *fakePipelineStore) FinishPipeline(_ context.Context, id sharedmodel.PipelineID, result model.PipelineResult) error {
	fake.calls = append(fake.calls, "finish "+id.String()+" "+result.Status)
	return fake.failWith
}

// DeletePipeline は、呼ばれたことを記録する。
func (fake *fakePipelineStore) DeletePipeline(_ context.Context, id sharedmodel.PipelineID) error {
	fake.calls = append(fake.calls, "delete "+id.String())
	return fake.failWith
}

// TestPipelineStep_Run は、実行中のパイプラインは step か結果を書き、削除中は行の削除を試み、他は何もしないことを確かめる。
func TestPipelineStep_Run(test *testing.T) {
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	succeeded := model.JobSucceeded
	done := model.Job{ID: "w0", Finished: true, Status: &succeeded}
	store := &fakePipelineStore{pipelines: []model.Pipeline{
		{ID: "expired", Deadline: now, Steps: []model.Job{{ID: "w1"}}},
		{ID: "done", Deadline: now, Steps: []model.Job{done}},
		{ID: "deleting", DeleteRequested: true},
		{ID: "tenant", TenantDeleting: true},
		{ID: "finished", Finished: true},
	}}
	step := NewPipelineStep(store, func() time.Time { return now })
	if err := step.Run(test.Context()); err != nil || step.Name() != "pipeline" {
		test.Fatalf("成功するはずが %v でした", err)
	}
	want := []string{"close w1 skipped", "finish done succeeded", "delete deleting"}
	if !slices.Equal(store.calls, want) {
		test.Errorf("%v のはずが %v でした", want, store.calls)
	}
	// 1つの失敗で、他を止めない
	store.calls, store.failWith = nil, errors.New("書けない")
	if err := step.Run(test.Context()); err == nil || len(store.calls) != len(want) {
		test.Errorf("全部を試してエラーのはずが %v、%v でした", store.calls, err)
	}
	store.listError = errors.New("読めない")
	if err := step.Run(test.Context()); err == nil {
		test.Error("一覧が読めなければエラーのはずです")
	}
}
