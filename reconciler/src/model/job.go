package model

import "time"

// JobCleanupDelay は、job の結果が記録されてから、Job と Pod を消すまでの時間。
// すぐ終わる job のログを、ログの収集が読めるようにするため(dev-docs/specs/04-job.md)。
const JobCleanupDelay = 30 * time.Second

// JobRecord は、DB の job の Workload の1行と、今の版の Spec、所属する Tenant の状態。
type JobRecord struct {
	WorkloadRecord
	StartedAt  *time.Time // 実行を始めた時刻(job_started_at)
	FinishedAt *time.Time // 結果を記録した時刻。watcher が書く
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
	case !record.TenantReady:
		return JobSkip
	default:
		return JobRun
	}
}
