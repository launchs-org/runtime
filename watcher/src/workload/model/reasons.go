package model

import (
	"slices"
	"time"

	"github.com/launchs-org/shared/model"
)

const (
	// readyHold は、準備ができてから、使えるとみなすまでの時間。minReadySeconds と同じ 10 秒。
	readyHold = 10 * time.Second
	// statusLag は、使えるようになってから、Deployment の数に出るまでの遅れの余裕(controller の更新と、読む時刻のずれ)。
	statusLag = 10 * time.Second
	// unavailableGrace は、反映が終わった後に、使える数が足りない状態を、失敗とみなすまでの時間。
	unavailableGrace = time.Minute
	// lookBack は、問題の時刻を見る範囲を、足りなくなった時刻より前に広げる幅。watcher が気づくまでの遅れの余裕。
	lookBack = time.Minute
	// configErrorHold は、コンテナの設定を作れない問題を、失敗とみなすまでの、Instance がノードに置かれてからの時間。
	// 置かれた直後は、kubelet が ConfigMap をまだ読めずに、一時的に出ることがある。
	configErrorHold = 10 * time.Second
	// readinessFloor は、readiness が通らないことを理由にするまでの、動き始めてからの時間の下限。起動の途中を失敗に見せないため。
	readinessFloor = 30 * time.Second
	// minDeployTimeout は、deploy_timeout_seconds の下限。これより短い前の版は、この値とみなす。
	minDeployTimeout = model.MinDeployTimeoutSeconds * time.Second
)

// reasonMessages は、理由の code ごとの、決まった日本語の文。Kubernetes の自由文は入れない
// (環境の情報が混ざることと、毎回変わる文で DB に書き続けることを避けるため)。
func reasonMessage(code string) string {
	switch code {
	case model.ReasonInvalidImageName:
		return "イメージの名前が正しくありません"
	case model.ReasonCreateContainerConfigError:
		return "コンテナの設定を作れません(設定の ConfigMap や Secret が使えない可能性があります)"
	case model.ReasonOOMKilled:
		return "メモリの上限を超えて止められました(終了コード 137 の強制終了を含む)"
	case model.ReasonQuotaExceeded:
		return "Tenant の上限を超えるため、Instance を作れません"
	case model.ReasonUnschedulable:
		return "Instance を置けるノードがありません"
	case model.ReasonCreateFailed:
		return "Instance を作れません"
	case model.ReasonEvicted:
		return "ノードから追い出されました(一時的なディスクの超過など)"
	case model.ReasonImagePullFailed:
		return "イメージを取得できません"
	case model.ReasonCrashLoop:
		return "起動してすぐ終了しています"
	case model.ReasonReadinessFailed:
		return "起動していますが、readiness の確認が通りません"
	case model.ReasonJobTimeout:
		return "job が timeout_seconds を超えました"
	case model.ReasonJobFailed:
		return "job が失敗しました"
	case model.ReasonDeployTimeout:
		return "反映が deploy_timeout_seconds の間に終わりませんでした"
	default:
		return "使える Instance の数が count に足りない状態が続いています"
	}
}

// fatal は、待っても直らない理由かを返す。反映の途中でこれが新しい Instance に出たら、時間切れを待たずに失敗にする。
// ImagePullBackOff のように、一時的なこともある理由は入れない。
func fatal(code string) bool {
	return code == model.ReasonInvalidImageName || code == model.ReasonCreateContainerConfigError || code == model.ReasonOOMKilled
}

// orderReasons は、code を、重複をまとめて、大事な順に並べた理由にする。知らない code は入れない。
func orderReasons(codes []string) []Reason {
	reasons := []Reason{}
	for _, code := range model.ReasonOrder() {
		if slices.Contains(codes, code) {
			reasons = append(reasons, Reason{Code: code, Message: reasonMessage(code)})
		}
	}
	return reasons
}

// isCurrent は、この Instance が、今のあるべき状態(版と再起動の回数)の Instance かを返す。
func (instance InstanceObservation) isCurrent(workload Workload) bool {
	return instance.SpecVersion == workload.SpecVersion && instance.RestartGeneration == workload.RestartGeneration
}

// usable は、準備ができて 10 秒続いていて、消えている途中でないかを返す。準備の時刻は、条件 Ready の lastTransitionTime で見る。
func (instance InstanceObservation) usable(now time.Time) bool {
	return !instance.Deleting && instance.Ready && now.Sub(instance.ReadySince) >= readyHold
}

// usableCount は、使える Instance の数を返す。
func (observation WorkloadObservation) usableCount(now time.Time) int {
	count := 0
	for _, instance := range observation.Instances {
		if instance.usable(now) {
			count++
		}
	}
	return count
}

// problemCodes は、Instance に見つかった問題と、Deployment の問題の code を集める。
//
//   - 準備が 10 秒続いている Instance は見ない(足りている Instance の昔の問題を、理由にしない)
//   - 終わった時刻のある問題は、cutoff より後のものだけ(台数を変えただけのときに、昔の記録で失敗にしないため)
//   - コンテナの設定を作れない問題は、Instance がノードに置かれて 10 秒たってから(置かれた直後の一時的な失敗を除く)
//   - readiness が通らない問題は、動き始めてから、30 秒と 猶予 + 間隔 × 失敗の回数の長い方を過ぎてから
//   - newOnly なら、今の版と再起動の回数の Instance だけを見る(反映の途中の、古い版の Instance の理由を入れないため)
func (observation WorkloadObservation) problemCodes(workload Workload, now, cutoff time.Time, newOnly bool) []string {
	var codes []string
	if observation.Problem != "" {
		codes = append(codes, observation.Problem)
	}
	for _, instance := range observation.Instances {
		if instance.Deleting || (newOnly && !instance.isCurrent(workload)) || instance.usable(now) {
			continue
		}
		for _, problem := range instance.Problems {
			if !problem.At.IsZero() && !problem.At.After(cutoff) {
				continue
			}
			if problem.Code == model.ReasonCreateContainerConfigError && now.Sub(instance.PlacedAt) < configErrorHold {
				continue
			}
			codes = append(codes, problem.Code)
		}
		if workload.readinessFailing(instance, now) {
			codes = append(codes, model.ReasonReadinessFailed)
		}
	}
	return codes
}

// readinessFailing は、動き始めたのに、readiness が通らない状態が、起動の途中とは言えない長さ続いているかを返す。
func (workload Workload) readinessFailing(instance InstanceObservation, now time.Time) bool {
	if workload.Readiness == nil || instance.Ready || instance.StartedAt.IsZero() {
		return false
	}
	grace := time.Duration(workload.Readiness.InitialDelaySeconds+workload.Readiness.PeriodSeconds*workload.Readiness.FailureThreshold) * time.Second
	return now.Sub(instance.StartedAt) > max(readinessFloor, grace)
}

// carriedCodes は、DB にある前の理由のうち、判断で付けた理由(deploy_timeout、instances_unavailable)を除いた code を返す。
// 失敗している間に、Instance の理由が一瞬見つからない回があっても、理由が付いたり消えたりしないようにするため。
func (workload Workload) carriedCodes() []string {
	var codes []string
	for _, reason := range workload.Reasons {
		if reason.Code != model.ReasonDeployTimeout && reason.Code != model.ReasonInstancesUnavailable {
			codes = append(codes, reason.Code)
		}
	}
	return codes
}

// wasDegraded は、DB にある状態が、今の generation を見て判断した degraded かを返す。
func (workload Workload) wasDegraded() bool {
	return workload.Status != nil && *workload.Status == WorkloadDegraded && workload.sameGeneration()
}

// deployTimeout は、反映を待つ時間を返す。下限より短い前の版は、下限とみなす。
func (workload Workload) deployTimeout() time.Duration {
	return max(time.Duration(workload.DeployTimeoutSecs)*time.Second, minDeployTimeout)
}
