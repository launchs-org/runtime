package model

import (
	"time"

	"github.com/launchs-org/reconciler/base/rule"
)

// JobCleanupDelay は、job の結果が記録されてから、Job と Pod を消すまでの時間。
// すぐ終わる job のログを、ログの収集が読めるようにするため(dev-docs/specs/04-job.md)。
const JobCleanupDelay = 30 * time.Second

// JobRecord は、DB の job の Workload の1行と、今の版の Spec、所属する Tenant の状態。
type JobRecord struct {
	WorkloadRecord
	StartedAt  *time.Time // 実行を始めた時刻(job_started_at)
	FinishedAt *time.Time // 結果を記録した時刻。watcher が書く
	Step       *JobTurn   // パイプラインの step でなければ nil
}

// JobTurn は、パイプラインの step の、順番と全体の制限時間。
type JobTurn struct {
	Waiting  bool      // 前の step に、まだ成功していないものがある
	Deadline time.Time // この時刻になったら、始めない(パイプラインの作成 + timeout_seconds)
}

// startable は、まだ始めていない job を、始めてよい順番と時刻かを返す。始めた後の job と、step でない job は true。
// 始めた後のものを止めないのは、Job の作り直しをしないため(途中で落ちた後の続きは、MarkJobStarted がもう一度確かめる)。
func (record JobRecord) startable(now time.Time) bool {
	return record.Step == nil || record.StartedAt != nil || (!record.Step.Waiting && now.Before(record.Step.Deadline))
}

// RunSeconds は、この回に Job を作るときの、パイプラインの残り時間の上限(秒)を返す。step でなければ 0(上限なし)。
// 秒は切り上げる(Kubernetes が、制限時間の前に止めないように)。最小は 1(0 は Kubernetes が受け付けないため)。
func (record JobRecord) RunSeconds(now time.Time) int {
	if record.Step == nil {
		return 0
	}
	return max(1, int((record.Step.Deadline.Sub(now)+time.Second-1)/time.Second))
}

// JobAction は、1つの job に対して、この回に行うこと。
type JobAction int

const (
	// JobSkip は、何もしない。
	JobSkip JobAction = iota
	// JobRun は、実行させる。
	JobRun
	// JobDelete は、Job と Pod を消す。
	JobDelete
)

// Action は、この job にこの回に行うことを決める。
//
//   - Tenant が削除中: 何もしない(namespace ごと消える)
//   - 削除中: 消す
//   - 結果が記録済み: 30 秒たったら消す。作り直すことは無い
//   - Tenant が ready でない: 何もしない
//   - パイプラインの step で、順番が来ていないか、全体の時間を過ぎた: 何もしない(Job を作らない)
//   - それ以外: 実行させる
func (record JobRecord) Action(now time.Time) JobAction {
	switch {
	case record.TenantDeleting:
		return JobSkip
	case record.DeleteRequested:
		return JobDelete
	case record.FinishedAt != nil:
		if now.Sub(*record.FinishedAt) >= JobCleanupDelay {
			return JobDelete
		}
		return JobSkip
	case !record.TenantReady, !record.startable(now):
		return JobSkip
	default:
		return JobRun
	}
}

// JobGuards は、job を作る前と、始める直前に、まだ続けてよいかを確かめる関数。
type JobGuards struct {
	// Wanted は、行がまだあり、削除中でないかを返す。Job を作る直前に呼ぶ。
	// 一覧を読んだ後に消された job の、Job と Secret を作らないため
	Wanted rule.CreateGuard
	// Start は、実行を始めることを DB に残し、始めてよいかを返す。
	Start rule.CreateGuard
}
