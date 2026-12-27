package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/launchs-org/watcher/base/rule"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/workload/model"
)

// PipelineStore は、パイプラインの読み書き(repository が満たす)。
type PipelineStore interface {
	ListPipelines(ctx context.Context) ([]model.Pipeline, error)
	// CloseStep は、step を終わらせ、event があれば、同じトランザクションで履歴に足す。
	CloseStep(ctx context.Context, id sharedmodel.WorkloadID, state model.JobState, event *model.WorkloadEvent) error
	FinishPipeline(ctx context.Context, id sharedmodel.PipelineID, result model.PipelineResult) error
	// DeletePipeline は、step と workspace が全部消えていれば、行を消す。
	DeletePipeline(ctx context.Context, id sharedmodel.PipelineID) error
}

// PipelineStep は、パイプラインの状態と制限時間を判断して DB に書く仕事(shared/service の Step)。
// DB だけを見るので、Kubernetes は読まない。step の結果を書く JobStep の後に動かす。
type PipelineStep struct {
	store PipelineStore
	now   func() time.Time
}

// NewPipelineStep は PipelineStep を作る。
func NewPipelineStep(store PipelineStore, now func() time.Time) *PipelineStep {
	return &PipelineStep{store: store, now: now}
}

// Name はログと区間に出す、仕事の名前。
func (step *PipelineStep) Name() string {
	return "pipeline"
}

// Run は、すべてのパイプラインを確かめる。1つの失敗で、他を止めない。
func (step *PipelineStep) Run(ctx context.Context) error {
	pipelines, err := step.store.ListPipelines(ctx)
	if err != nil {
		return fmt.Errorf("パイプラインの一覧の読み込み: %w", err)
	}
	var failures []error
	for _, pipeline := range pipelines {
		if err := step.observe(ctx, pipeline); err != nil {
			failures = append(failures, fmt.Errorf("パイプライン %s の確認: %w", pipeline.ID, err))
		}
	}
	return errors.Join(failures...)
}

// observe は1つのパイプラインを判断して書く。
func (step *PipelineStep) observe(ctx context.Context, pipeline model.Pipeline) error {
	switch pipeline.Action() {
	case rule.ActionFinishDelete:
		return step.store.DeletePipeline(ctx, pipeline.ID)
	case rule.ActionObserve:
		return step.judge(ctx, pipeline)
	default:
		return nil
	}
}

// judge は、step を終わらせるか、パイプラインを終わらせる。
func (step *PipelineStep) judge(ctx context.Context, pipeline model.Pipeline) error {
	now := step.now().UTC().Truncate(time.Microsecond)
	decision := pipeline.Judge(now)
	for _, closing := range decision.Closes {
		slog.InfoContext(ctx, "パイプラインの step を終わらせます", "pipeline_id", string(pipeline.ID), "workload_id", closing.Step.ID.String(), "status", closing.State.Status)
		if err := step.store.CloseStep(ctx, closing.Step.ID, closing.State, closing.Step.EventOf(closing.State, now)); err != nil {
			return err
		}
	}
	if decision.Result == nil {
		return nil
	}
	slog.InfoContext(ctx, "パイプラインが終わりました", "pipeline_id", string(pipeline.ID), "status", decision.Result.Status)
	return step.store.FinishPipeline(ctx, pipeline.ID, *decision.Result)
}
