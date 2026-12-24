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
	if !observation.Found {
		return true
	}
	// Instance のひな形が今の版と再起動の回数になるまでは止まり終わりとしない(0 台に変えると同時に版も変えたとき、古い版のひな形のまま
	// stopped と見て、反映済みの版を今の版にしてしまわないため)
	return observation.DesiredInstances == 0 && observation.ObservedGeneration >= observation.Generation && observation.templateMatches(workload)
}

// running は、全台が今の版と再起動の回数で使える状態かを返す。
// 再起動の途中(古い注釈の Instance が準備できている)は、ひな形の注釈が今の回数でないか、更新済みの数が足りないので、running にならない。
func (observation WorkloadObservation) running(workload Workload) bool {
	if !observation.Found || workload.Count == 0 || observation.ObservedGeneration < observation.Generation {
		return false
	}
	return observation.templateMatches(workload) && observation.DesiredInstances == workload.Count &&
		observation.UpdatedInstances == workload.Count && observation.AvailableInstances == workload.Count && observation.TotalInstances == workload.Count
}

// templateMatches は、Instance のひな形が、今の版と再起動の回数かを返す。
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
	if workload.Count == 0 {
		// 止める途中は、失敗にしない(時間切れも、理由による失敗も見ない)。Instance が消えるのを待つだけ
		return state
	}
	state.NeedsFailedInstances = true
	found := observation.problemCodes(workload, now, state.UnreadySince.Add(-lookBack), true)
	found = workload.withCarried(found)
	// 一度 degraded にしたら、全台が使えるようになる(done)か generation が変わるまで、degraded のまま
	failed := workload.wasDegraded() || slices.ContainsFunc(found, fatal)
	// 時間切れ。全台がそろって Ready になってから間もないなら、時間切れにしない(入れ替えの終わりぎわで失敗にしないため)。
	// ほかの理由ですでに失敗しているときは、取り下げないので、時間切れの理由も付ける(理由の無い degraded にしないため)
	if now.Sub(*state.UnreadySince) >= workload.deployTimeout() && (failed || !observation.justBecameReady(workload, now, true)) {
		failed = true
		found = append(found, model.ReasonDeployTimeout)
	}
	if failed {
		state.Status = WorkloadDegraded
	}
	state.Reasons = orderReasons(found)
	return state
}

// withCarried は、DB にある前の理由を、見つかった理由に足す。
// degraded の間に、この回は理由が見つからなくても、前の理由を引き継ぐ(理由が付いたり消えたりしないため)。
// 見つかった回でも、待っても直らない理由(oom_killed など)は、残して足す。
func (workload Workload) withCarried(found []string) []string {
	if !workload.wasDegraded() {
		return found
	}
	if len(found) == 0 {
		return workload.carriedCodes()
	}
	for _, code := range workload.carriedCodes() {
		if fatal(code) {
			found = append(found, code)
		}
	}
	return found
}

// justBecameReady は、count 台がすべて Ready で、そろってから間もない(続くのを待つ 10 秒と、Deployment の数に出るまでの遅れの間)かを返す。
// currentOnly なら、今の版と再起動の回数の Instance だけを数える(まだ動いている古い版の Instance に、判断を左右されないため)。
// 期限を設けるのは、Ready のまま、ほかの理由でいつまでも終わらない入れ替えを、時間切れにできるようにするため。
func (observation WorkloadObservation) justBecameReady(workload Workload, now time.Time, currentOnly bool) bool {
	ready, recent := 0, false
	for _, instance := range observation.Instances {
		if instance.Deleting || !instance.Ready || (currentOnly && !instance.isCurrent(workload)) {
			continue
		}
		ready++
		recent = recent || now.Sub(instance.ReadySince) < readyHold+statusLag
	}
	return workload.Count > 0 && ready >= workload.Count && recent
}

// rolloutStart は、反映の途中の、時間を測り始めた時刻を返す。
// 一度入れたら、その状態が続く間は(同じ generation で)動かさず、Tenant が一時的に ready でなくなっても測り続ける。
// generation が変わったのを初めて見たとき(observed_generation が違う)と、反映の途中なのに NULL のときは、今の時刻を入れる。
// 測り始めを待つ(nil)のは、まだ入っていなくて、Tenant が ready になっていないときだけ。
func rolloutStart(workload Workload, now time.Time) *time.Time {
	if workload.UnreadySince != nil && workload.sameGeneration() {
		return workload.UnreadySince
	}
	if !workload.TenantReady {
		return nil
	}
	return &now
}

// replacing は、本当に入れ替えの途中かを返す(古いひな形の Instance が残っている、または Deployment の controller が
// 最新の世代をまだ見ていない)。Deployment が無い、作れない(ReplicaFailure)、単に足りないときは、入れ替えとは言えない。
func (observation WorkloadObservation) replacing() bool {
	return observation.Found && observation.Problem == "" &&
		(observation.TotalInstances > observation.UpdatedInstances || observation.ObservedGeneration < observation.Generation)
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
	state.UnreadySince, state.NeedsFailedInstances = &start, true
	found := observation.problemCodes(workload, now, start.Add(-lookBack), false)
	// 実行基盤の更新などで、あるべき状態は同じまま入れ替えが起きている間は、入れ替えが終わるまで待つ時間を使う
	// (短い deploy_timeout_seconds で、入れ替えでないときより早く失敗にしないよう、長い方にする)
	limit := unavailableGrace
	if observation.replacing() {
		limit = max(unavailableGrace, workload.deployTimeout())
	}
	if now.Sub(start) >= limit && observation.justBecameReady(workload, now, false) {
		// 全台がそろって Ready で、10 秒たっていないだけ。今の状態を保つ
		if workload.wasDegraded() {
			state.Status = WorkloadDegraded
			state.Reasons = append([]Reason{}, workload.Reasons...)
		}
		return state
	}
	// 一度 degraded にしたら、使える数が count に戻るまで degraded のまま(入れ替えが始まって期限が伸びても取り下げない)
	if now.Sub(start) >= limit || workload.wasDegraded() {
		state.Status = WorkloadDegraded
		found = workload.withCarried(found)
		found = append(found, model.ReasonInstancesUnavailable)
	}
	state.Reasons = orderReasons(found)
	return state
}
