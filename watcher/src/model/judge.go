package model

import (
	"slices"
	"time"

	"github.com/launchs-org/shared/model"
)

// Judge は、様子から Workload の状態を判断する。時計は引数で受け取る(同じ入力から同じ結果になる純粋な関数)。
//
// 反映の途中か、終わった後かは、DB の settled_generation と generation だけで決める(watcher が再起動しても、同じ判断になる)。
//
//   - 反映の途中: 全台が今の版と再起動の回数で使える状態になれば、running(count が 0 なら stopped)にして、settled_generation を
//     generation にする。ならなければ progressing。unready_since から deploy_timeout_seconds を過ぎるか、新しい Instance に
//     待っても直らない理由が出れば degraded
//   - 終わった後: 使える Instance(準備が 10 秒続いたもの)が count に足りない状態が 60 秒続いたら degraded。直れば running
func (observation WorkloadObservation) Judge(workload Workload, now time.Time) WorkloadState {
	now = now.UTC().Truncate(time.Microsecond)
	state := WorkloadState{
		Status: WorkloadProgressing, ReadyCount: observation.ReadyInstanceCount, ObservedSpecVersion: workload.ObservedSpecVersion,
		ObservedGeneration: workload.Generation, SettledGeneration: workload.SettledGeneration, UnreadySince: workload.UnreadySince,
		Reasons: []Reason{},
	}
	if workload.settled() {
		return observation.judgeSettled(workload, state, now)
	}
	return observation.judgeRollout(workload, state, now)
}

// done は、全台への反映が終わったかを返す(count が 0 なら、止まり終わったか)。
func (observation WorkloadObservation) done(workload Workload) bool {
	if workload.Count == 0 {
		return observation.stopped(workload)
	}
	return observation.running(workload)
}

// stopped は、止まり終わっているかを返す。
func (observation WorkloadObservation) stopped(workload Workload) bool {
	if workload.Count != 0 || observation.InstanceCount != 0 {
		return false
	}
	if !observation.DeploymentFound {
		return true
	}
	// Pod のひな形が今の版と再起動の回数になるまでは止まり終わりとしない(0 台に変えると同時に版も変えたとき、古い版のひな形のまま
	// stopped と見て、反映済みの版を今の版にしてしまわないため)
	return observation.SpecReplicas == 0 && observation.ObservedGeneration >= observation.Generation && observation.templateMatches(workload)
}

// running は、全台が今の版と再起動の回数で使える状態かを返す。
// 再起動の途中(古い注釈の Pod が準備できている)は、ひな形の注釈が今の回数でないか、更新済みの数が足りないので、running にならない。
func (observation WorkloadObservation) running(workload Workload) bool {
	if !observation.DeploymentFound || workload.Count == 0 || observation.ObservedGeneration < observation.Generation {
		return false
	}
	return observation.templateMatches(workload) && observation.SpecReplicas == workload.Count &&
		observation.UpdatedReplicas == workload.Count && observation.AvailableReplicas == workload.Count && observation.Replicas == workload.Count
}

// templateMatches は、Pod のひな形が、今の版と再起動の回数かを返す。
func (observation WorkloadObservation) templateMatches(workload Workload) bool {
	return observation.TemplateSpecVersion == workload.SpecVersion && observation.TemplateRestartGeneration == workload.RestartGeneration
}

// judgeRollout は、反映の途中の判断。
func (observation WorkloadObservation) judgeRollout(workload Workload, state WorkloadState, now time.Time) WorkloadState {
	if observation.done(workload) {
		version, settled := workload.SpecVersion, workload.Generation
		state.Status = WorkloadRunning
		if workload.Count == 0 {
			state.Status = WorkloadStopped
		}
		state.ObservedSpecVersion, state.SettledGeneration, state.UnreadySince = &version, &settled, nil
		return state
	}
	state.UnreadySince = rolloutStart(workload, now)
	if state.UnreadySince == nil {
		return state // Tenant の用意を待っている。測り始めない
	}
	state.NeedsFailedPods = true
	found := observation.problemCodes(workload, now, state.UnreadySince.Add(-lookBack), true)
	if len(found) == 0 && workload.wasDegraded() {
		found = workload.carriedCodes()
	}
	timedOut := now.Sub(*state.UnreadySince) >= workload.deployTimeout()
	if timedOut {
		found = append(found, model.ReasonDeployTimeout)
	}
	if timedOut || slices.ContainsFunc(found, fatal) {
		state.Status = WorkloadDegraded
	}
	state.Reasons = orderReasons(found)
	return state
}

// rolloutStart は、反映の途中の、時間を測り始めた時刻を返す。
// 一度入れたら、その状態が続く間は動かさない。generation が変わったのを初めて見たとき(observed_generation が違う)と、
// 反映の途中なのに NULL のとき(列を足す前からある行、Tenant の用意を待っていた行)は、今の時刻を入れる。
// Tenant が ready になるまでは、測り始めない(nil)。
func rolloutStart(workload Workload, now time.Time) *time.Time {
	if !workload.TenantReady {
		return nil
	}
	if workload.UnreadySince != nil && workload.sameGeneration() {
		return workload.UnreadySince
	}
	return &now
}

// judgeSettled は、反映が終わった後の判断。
func (observation WorkloadObservation) judgeSettled(workload Workload, state WorkloadState, now time.Time) WorkloadState {
	state.UnreadySince = nil
	if workload.Count == 0 {
		if observation.stopped(workload) {
			state.Status = WorkloadStopped
		}
		return state
	}
	state.Status = WorkloadRunning
	if observation.usableCount(now) >= workload.Count {
		return state
	}
	start := now
	if workload.UnreadySince != nil {
		start = *workload.UnreadySince
	}
	state.UnreadySince, state.NeedsFailedPods = &start, true
	found := observation.problemCodes(workload, now, start.Add(-lookBack), false)
	// 実行基盤の更新などで、あるべき状態は同じまま入れ替えが起きている間は、入れ替えが終わるまで待つ時間を使う
	limit := unavailableGrace
	if observation.UpdatedReplicas < workload.Count || observation.Replicas > workload.Count {
		limit = workload.deployTimeout()
	}
	if now.Sub(start) >= limit {
		state.Status = WorkloadDegraded
		if len(found) == 0 && workload.wasDegraded() {
			found = workload.carriedCodes()
		}
		found = append(found, model.ReasonInstancesUnavailable)
	}
	state.Reasons = orderReasons(found)
	return state
}
