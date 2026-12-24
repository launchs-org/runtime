// Package service は、履歴 の様子を DB に書き戻す手順を持つ。
package service

import (
	"context"
	"errors"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/history/model"
)

// exitsPerRun は、1回に書く、終わった Instance の数。溜まっていても、状態の書き戻しを長く待たせないため。
const exitsPerRun = 500

// ExitStore は、終わった Instance の記録を書く(repository が満たす)。
type ExitStore interface {
	// RecordExit は1件書く。同じ終了がもうあれば、何もしない。
	RecordExit(ctx context.Context, exit model.InstanceExit) error
}

// ExitSource は、集めた終了を渡す(cluster が満たす)。
type ExitSource interface {
	Pending(limit int) []model.InstanceExit
	Done(exit model.InstanceExit)
}

// InstanceExitStep は、終わった Instance を DB に書く仕事(shared/service の Step)。
type InstanceExitStep struct {
	store  ExitStore
	source ExitSource
}

// NewInstanceExitStep は InstanceExitStep を作る。
func NewInstanceExitStep(store ExitStore, source ExitSource) *InstanceExitStep {
	return &InstanceExitStep{store: store, source: source}
}

// Name はログと区間に出す、仕事の名前。
func (step *InstanceExitStep) Name() string {
	return "instance_exit"
}

// Run は、集まっている終了を書く。書けなかったものは残り、次の回でやり直す。
// リーダーでない台も動かす。1台が止まっている間に消えた Instance を、もう1台が残せるようにするため(同じ終了は、DB で1行になる)。
// 終わった事実を足すだけで、写しが古くても間違いにならないので、API を読み直さない(RequireLive は要らない)。
func (step *InstanceExitStep) Run(ctx context.Context) error {
	var failures []error
	for _, exit := range step.source.Pending(exitsPerRun) {
		if err := step.store.RecordExit(ctx, exit); err != nil {
			failures = append(failures, err)
			continue
		}
		step.source.Done(exit)
	}
	return errors.Join(failures...)
}

// RunFor は、終了が集まったらすぐに書く。どの Workload のものでも、集まっている分をまとめて書く。
func (step *InstanceExitStep) RunFor(ctx context.Context, _ sharedmodel.Change) error {
	return step.Run(ctx)
}
