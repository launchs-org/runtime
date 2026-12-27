package model

import (
	"slices"
	"time"

	"github.com/launchs-org/watcher/base/rule"

	"github.com/launchs-org/shared/model"
)

// Job の status の値は、runner と同じ意味で使う。
const (
	// JobRunning は、実行中(始める前も含む)。
	JobRunning = model.WorkloadStatusRunning
	// JobSucceeded は、成功して終わった。
	JobSucceeded = model.WorkloadStatusSucceeded
	// JobFailed は、失敗して終わった。
	JobFailed = model.WorkloadStatusFailed
)

// noInstanceGrace は、job を始めてから Instance が1つも無い状態を、理由にするまでの時間。
const noInstanceGrace = time.Minute

// Job は、DB に書かれた job の Workload のうち、watcher が判断するのに要るもの。
type Job struct {
	ID                 model.WorkloadID
	TenantID           model.TenantID
	Name               string
	Generation         int64
	DeleteRequested    bool
	TenantDeleting     bool
	StartedAt          *time.Time // reconciler が実行を始めた時刻
	Finished           bool       // 結果を記録済み(finished_at がある)
	FinishedAt         *time.Time // 結果を記録した時刻。パイプラインの step の判断に使う
	Status             *string
	Reasons            []Reason
	ObservedGeneration *int64
	ReadyCount         *int
}

// Namespace は Workload がある namespace 名を返す。
func (job Job) Namespace() string {
	return job.TenantID.Namespace()
}

// Action は、この job にこの回に行うことを決める。結果を記録した job は、もう見ない(記録は変えない)。
func (job Job) Action() rule.Action {
	switch {
	case job.TenantDeleting:
		return rule.ActionSkip
	case job.DeleteRequested:
		return rule.ActionFinishDelete
	case job.Finished:
		return rule.ActionSkip
	default:
		return rule.ActionObserve
	}
}

// JobObservation は、Kubernetes にある job のものの様子。
type JobObservation struct {
	Found            bool // この Workload の Job がある
	Suspended        bool // まだ動かしていない
	Complete         bool // 成功して終わった
	Failed           bool // 失敗して終わった
	DeadlineExceeded bool // 失敗の理由が時間切れ
	Instances        []InstanceObservation
}

// JobState は、判断した job の状態。
type JobState struct {
	Status             string
	Reasons            []Reason
	ReadyCount         int
	ObservedGeneration int64
	ExitCode           *int
	Output             *string    // コンテナが終了メッセージに書いた文字列。終了コードと同じ Instance のもの
	FinishedAt         *time.Time // 終わっていなければ nil
}

// Judge は、job の状態を判断する。書くことが無い(まだ何も分からない)ときは false。
//
//   - Job が無い: 始める前なら何も書かない。始めた後なら failed(作り直さないので、結果は分からないまま)
//   - Job の条件が成功か失敗: そのとおりに記録する
//   - 待っても直らない理由がある: 条件を待たずに failed
//   - それ以外: running。分かる理由を付ける
func (observation JobObservation) Judge(job Job, now time.Time) (JobState, bool) {
	state := JobState{Status: JobRunning, ObservedGeneration: job.Generation}
	codes := observation.problemCodes(now)
	// 終わるときには Instance が消えていることがあるので、実行中に書いた理由を引き継ぐ
	carried := append(job.carriedCodes(), codes...)
	switch {
	case !observation.Found && job.StartedAt == nil:
		return JobState{}, false
	case !observation.Found:
		return state.finish(JobFailed, append(carried, model.ReasonJobFailed), nil, now), true
	case observation.Complete:
		succeeded := 0
		// 成功した回の結果だけを使う。成功した Pod が先に消えて、失敗した回の Pod だけが残っていても、その文字列は返さない
		state.Output = observation.lastOutput(func(code int) bool { return code == 0 })
		return state.finish(JobSucceeded, nil, &succeeded, now), true
	case observation.Failed:
		if observation.DeadlineExceeded {
			// 時間切れで止められた回の終了コードは分からないので、前の回の値を返さない
			return state.finish(JobFailed, append(carried, model.ReasonJobTimeout), nil, now), true
		}
		state.Output = observation.lastOutput(anyExitCode)
		return state.finish(JobFailed, append(carried, model.ReasonJobFailed), observation.lastExitCode(), now), true
	}
	return observation.judgeRunning(job, state, codes, now), true
}

// judgeRunning は、Job の条件がまだ終わりでないときの判断。
func (observation JobObservation) judgeRunning(job Job, state JobState, codes []string, now time.Time) JobState {
	// 待っても直らない理由は、条件を待たない。OOMKilled はやり直すので、ここでは失敗にしない
	if slices.Contains(codes, model.ReasonInvalidImageName) || slices.Contains(codes, model.ReasonCreateContainerConfigError) {
		return state.finish(JobFailed, codes, nil, now)
	}
	if !observation.Suspended && job.StartedAt != nil && len(observation.Instances) == 0 && now.Sub(*job.StartedAt) >= noInstanceGrace {
		codes = append(codes, model.ReasonCreateFailed)
	}
	state.Reasons = orderReasons(codes)
	for _, instance := range observation.Instances {
		if instance.Ready && !instance.Deleting && instance.ExitCode == nil {
			state.ReadyCount++
		}
	}
	return state
}

// carriedCodes は、DB にある理由の code を返す。
func (job Job) carriedCodes() []string {
	codes := make([]string, 0, len(job.Reasons))
	for _, reason := range job.Reasons {
		codes = append(codes, reason.Code)
	}
	return codes
}

// finish は、終わった状態にする。
func (state JobState) finish(status string, codes []string, exitCode *int, now time.Time) JobState {
	state.Status, state.Reasons, state.ExitCode, state.FinishedAt = status, orderReasons(codes), exitCode, &now
	return state
}

// problemCodes は、Instance に見つかった理由を集める。
// 終了コードが 0 でないこと(crash_loop)は、job の失敗そのものなので、理由にしない(文が「起動してすぐ終了」で合わない)。
func (observation JobObservation) problemCodes(now time.Time) []string {
	var codes []string
	for _, instance := range observation.Instances {
		for _, problem := range instance.Problems {
			switch {
			case problem.Code == model.ReasonCrashLoop:
			case problem.Code == model.ReasonCreateContainerConfigError && now.Sub(instance.PlacedAt) < configErrorHold:
			default:
				codes = append(codes, problem.Code)
			}
		}
	}
	return codes
}

// lastExitCode は、最後に終わった Instance の終了コードを返す。残っていなければ nil。
func (observation JobObservation) lastExitCode() *int {
	if instance, found := observation.lastExited(anyExitCode); found {
		return instance.ExitCode
	}
	return nil
}

// lastOutput は、終了コードが wanted に合う Instance のうち、最後に終わったものの終了メッセージを返す。無ければ nil。
func (observation JobObservation) lastOutput(wanted func(code int) bool) *string {
	instance, _ := observation.lastExited(wanted)
	return jobOutput(instance.Message)
}

// anyExitCode は、どの終了コードも選ぶ。
func anyExitCode(int) bool { return true }

// lastExited は、終了コードが wanted に合う Instance のうち、最後に終わったものを返す。
func (observation JobObservation) lastExited(wanted func(code int) bool) (InstanceObservation, bool) {
	var last InstanceObservation
	found := false
	for _, instance := range observation.Instances {
		if instance.ExitCode != nil && wanted(*instance.ExitCode) && (!found || instance.ExitedAt.After(last.ExitedAt)) {
			last, found = instance, true
		}
	}
	return last, found
}

// Matches は、DB にある状態が、判断した状態と同じかを返す。終わった判断は、必ず書く。
func (job Job) Matches(state JobState) bool {
	return state.FinishedAt == nil && job.Status != nil && *job.Status == state.Status &&
		job.ReadyCount != nil && *job.ReadyCount == state.ReadyCount &&
		job.ObservedGeneration != nil && *job.ObservedGeneration == state.ObservedGeneration &&
		sameReasons(job.Reasons, state.Reasons)
}
