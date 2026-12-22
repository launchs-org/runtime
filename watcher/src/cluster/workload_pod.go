package cluster

import (
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

// podObservation は、Pod から、版、再起動の回数、準備の時刻、問題を取り出す。Kubernetes の言葉は、ここで実行基盤の理由の code にする。
func podObservation(pod *corev1.Pod) model.PodObservation {
	observed := model.PodObservation{
		RestartGeneration: restartGeneration(pod.Annotations), Deleting: pod.DeletionTimestamp != nil, PlacedAt: pod.CreationTimestamp.Time,
	}
	observed.SpecVersion, _ = strconv.Atoi(pod.Labels[sharedmodel.LabelSpecVersion])
	for _, condition := range pod.Status.Conditions {
		switch {
		case condition.Type == corev1.PodReady && condition.Status == corev1.ConditionTrue:
			observed.Ready, observed.ReadySince = true, condition.LastTransitionTime.Time
		case condition.Type == corev1.PodScheduled && condition.Status == corev1.ConditionTrue:
			observed.PlacedAt = condition.LastTransitionTime.Time
		case condition.Type == corev1.PodScheduled && condition.Status == corev1.ConditionFalse && condition.Reason == corev1.PodReasonUnschedulable:
			observed.Problems = append(observed.Problems, model.PodProblem{Code: sharedmodel.ReasonUnschedulable})
		}
	}
	if pod.Status.Reason == "Evicted" {
		observed.Problems = append(observed.Problems, model.PodProblem{Code: sharedmodel.ReasonEvicted, At: lastTransition(pod)})
	}
	for index := range pod.Status.ContainerStatuses {
		status := &pod.Status.ContainerStatuses[index]
		if running := status.State.Running; running != nil && running.StartedAt.After(observed.StartedAt) {
			observed.StartedAt = running.StartedAt.Time
		}
		observed.Problems = append(observed.Problems, containerProblems(status, killedMeansOOM(pod, status.Name))...)
		if terminated := status.State.Terminated; terminated != nil {
			code := int(terminated.ExitCode)
			observed.ExitCode, observed.ExitedAt = &code, terminated.FinishedAt.Time
		}
	}
	return observed
}

// lastTransition は、Pod の条件が最後に変わった時刻を返す。追い出された時刻の代わりに使う。無ければ作られた時刻。
func lastTransition(pod *corev1.Pod) time.Time {
	latest := pod.CreationTimestamp.Time
	for _, condition := range pod.Status.Conditions {
		if condition.LastTransitionTime.After(latest) {
			latest = condition.LastTransitionTime.Time
		}
	}
	return latest
}

// containerProblems は、コンテナの今の待ち(waiting)と、今と前回の終了(terminated)から、問題を取り出す。
// 前回の終了も見るのは、再起動を待っている間は、今の状態が待ちになり、終了の理由(OOMKilled など)が前回の方にしか残らないため。
func containerProblems(status *corev1.ContainerStatus, killedIsOOM bool) []model.PodProblem {
	var problems []model.PodProblem
	if waiting := status.State.Waiting; waiting != nil {
		if code := waitingCode(waiting.Reason); code != "" {
			problems = append(problems, model.PodProblem{Code: code})
		}
	}
	for _, terminated := range []*corev1.ContainerStateTerminated{status.State.Terminated, status.LastTerminationState.Terminated} {
		if terminated == nil {
			continue
		}
		code := sharedmodel.ReasonCrashLoop
		if terminated.Reason == "OOMKilled" || (killedIsOOM && terminated.ExitCode == 137 && terminated.Reason == "Error") {
			code = sharedmodel.ReasonOOMKilled
		}
		problems = append(problems, model.PodProblem{Code: code, At: terminated.FinishedAt.Time})
	}
	return problems
}

// killedMeansOOM は、終了コード 137(強制終了)で理由が Error のコンテナを、メモリ不足とみなしてよいかを返す。
// ランタイムによっては(検証用の環境、gVisor)、メモリ不足の kill を OOMKilled と報告しないため。
// liveness が付いていると、確認の失敗で止められたのと区別できず、消えている途中の Pod は、消すために止められたので、みなさない。
// ノードから追い出された Pod や、ノードの停止で終わった Pod(Failed か、Pod の reason がある)も、kubelet が強制終了すると 137 に
// なるので、みなさない。みなすと、待っても直らない理由になり、作り直せば直るのに、反映の途中ですぐ失敗にしてしまうため。
func killedMeansOOM(pod *corev1.Pod, containerName string) bool {
	if pod.DeletionTimestamp != nil || pod.Status.Reason != "" {
		return false
	}
	// job の Pod(作り直さない)は、コンテナが終われば必ず Failed になるので、Failed では除かない
	if pod.Status.Phase == corev1.PodFailed && pod.Spec.RestartPolicy != corev1.RestartPolicyNever {
		return false
	}
	for index := range pod.Spec.Containers {
		if pod.Spec.Containers[index].Name == containerName && pod.Spec.Containers[index].LivenessProbe != nil {
			return false
		}
	}
	return true
}

// waitingCode は、コンテナが待っている理由(Kubernetes の言葉)を、実行基盤の理由の code にする。どれでもなければ空(入れない)。
func waitingCode(reason string) string {
	switch reason {
	case "InvalidImageName":
		return sharedmodel.ReasonInvalidImageName
	case "CreateContainerConfigError":
		return sharedmodel.ReasonCreateContainerConfigError
	case "ErrImagePull", "ImagePullBackOff":
		return sharedmodel.ReasonImagePullFailed
	case "CrashLoopBackOff", "CreateContainerError", "RunContainerError", "StartError", "ContainerCannotRun":
		return sharedmodel.ReasonCrashLoop
	default:
		return ""
	}
}
