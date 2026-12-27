package model

import (
	"slices"
	"time"

	"github.com/launchs-org/watcher/base/rule"

	"github.com/launchs-org/shared/model"
)

const (
	// deadlineSlack は、時間切れで止められた step を、全体の制限時間のせいとみなすときに許す早さ。
	// Kubernetes は Job の開始時刻を秒に切り捨てて数えるので、DB の制限時間より 1 秒近く早く止めることがある(時計のずれの分も足す)。
	deadlineSlack = 2 * time.Second
	// startedStepGrace は、制限時間を過ぎてから、始めた step をここで閉じるまで待つ時間。始めた step の結果は、
	// Job を見る JobStep の判定を優先する(期限内に成功した step を、観測の前に失敗にしないため)。Job の失敗の条件は
	// Pod が止まってから付くので、stop_grace_seconds の上限(300 秒)より長くする。
	startedStepGrace = 6 * time.Minute
)

// Pipeline は、DB に書かれたパイプラインと、実行順の step のうち、watcher が判断するのに要るもの。
type Pipeline struct {
	ID              model.PipelineID
	TenantID        model.TenantID
	DeleteRequested bool
	TenantDeleting  bool
	Finished        bool      // 結果を記録済み(finished_at がある)
	Deadline        time.Time // 全体の制限時間(作成 + timeout_seconds)
	Steps           []Job
}

// StepClose は、動かさずに(あるいは途中で)終わらせる step と、書く状態。
type StepClose struct {
	Step  Job
	State JobState
}

// PipelineResult は、終わったパイプラインの状態。
type PipelineResult struct {
	Status     string
	Reason     *string
	FinishedAt time.Time
}

// PipelineDecision は、この回に書くこと。終わっていない step がある回は Result が nil。
type PipelineDecision struct {
	Closes []StepClose
	Result *PipelineResult
}

// Action は、このパイプラインにこの回に行うことを決める。
func (pipeline Pipeline) Action() rule.Action {
	switch {
	case pipeline.TenantDeleting:
		return rule.ActionSkip
	case pipeline.DeleteRequested:
		return rule.ActionFinishDelete
	case pipeline.Finished:
		return rule.ActionSkip
	default:
		return rule.ActionObserve
	}
}

// succeeded は、step が成功して終わったかを返す。
func (job Job) succeeded() bool {
	return job.Finished && job.Status != nil && *job.Status == JobSucceeded
}

// Judge は、パイプラインの状態を判断する。時計は引数で受け取る。
//
//   - 前の step が成功でない終わり方をした: 後ろの step は実行しない(skipped)
//   - 制限時間になった: 始めていない step は skipped
//   - 制限時間から startedStepGrace たった: 始めた step がまだ終わっていなければ failed(job_timeout)
//   - 全部の step が終わった(読んだ時点で): 全部成功なら succeeded、他は failed
//
// step を終わらせる回と、パイプラインを終わらせる回は分ける。step の書き込みは、reconciler が同時に始めると
// 通らないことがあるので、終わったことを読み直してから、パイプラインを終わらせる。
func (pipeline Pipeline) Judge(now time.Time) PipelineDecision {
	expired := !now.Before(pipeline.Deadline)
	overdue := !now.Before(pipeline.Deadline.Add(startedStepGrace))
	decision := PipelineDecision{}
	broken, unfinished := false, false
	for _, step := range pipeline.Steps {
		if step.Finished {
			broken = broken || !step.succeeded()
			continue
		}
		unfinished = true
		switch {
		case (broken || expired) && step.StartedAt == nil:
			decision.Closes = append(decision.Closes, step.closeAs(model.WorkloadStatusSkipped, nil, now))
		case overdue && step.StartedAt != nil:
			decision.Closes = append(decision.Closes, step.closeAs(JobFailed, []string{model.ReasonJobTimeout}, now))
		}
	}
	if !unfinished {
		decision.Result = pipeline.result(now)
	}
	return decision
}

// closeAs は、step を status で終わらせる書き込みを作る。すでにある理由は引き継ぐ。
func (job Job) closeAs(status string, codes []string, now time.Time) StepClose {
	if status == JobFailed {
		codes = append(job.carriedCodes(), codes...)
	}
	state := JobState{Status: status, Reasons: orderReasons(codes), ObservedGeneration: job.Generation, FinishedAt: &now}
	return StepClose{Step: job, State: state}
}

// result は、全部の step が終わったパイプラインの状態を返す。
func (pipeline Pipeline) result(now time.Time) *PipelineResult {
	index := slices.IndexFunc(pipeline.Steps, func(step Job) bool { return !step.succeeded() })
	if index < 0 {
		return &PipelineResult{Status: model.PipelineStatusSucceeded, FinishedAt: now}
	}
	reason := model.PipelineReasonStepFailed
	if pipeline.timedOut(pipeline.Steps[index]) {
		reason = model.PipelineReasonTimeout
	}
	return &PipelineResult{Status: model.PipelineStatusFailed, Reason: &reason, FinishedAt: now}
}

// timedOut は、最初に成功しなかった step が、全体の制限時間のせいで終わったかを返す。次のどれかなら時間切れ。
//   - 前の step が全部成功したのに skipped
//   - 始めた step が、制限時間より後に失敗で終わった(理由は問わない。開始の記録の直後に reconciler が落ちると、
//     Job が無いまま job_failed になる)
//   - 時間切れの理由があり、制限時間の直前(deadlineSlack)より後に終わった(それより前は、step 自身の timeout_seconds)
func (pipeline Pipeline) timedOut(step Job) bool {
	if step.Status != nil && *step.Status == model.WorkloadStatusSkipped {
		return true
	}
	if step.FinishedAt == nil {
		return false
	}
	if step.StartedAt != nil && !step.FinishedAt.Before(pipeline.Deadline) {
		return true
	}
	timeout := slices.ContainsFunc(step.Reasons, func(reason Reason) bool { return reason.Code == model.ReasonJobTimeout })
	return timeout && !step.FinishedAt.Before(pipeline.Deadline.Add(-deadlineSlack))
}
