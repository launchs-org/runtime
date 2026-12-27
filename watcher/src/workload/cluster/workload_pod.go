package cluster

import (
	"strconv"

	podbase "github.com/launchs-org/watcher/base/pod"

	corev1 "k8s.io/api/core/v1"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/workload/model"
)

// podObservation は、Pod から、版、再起動の回数、準備の時刻、問題を取り出す。Kubernetes の言葉は、ここで実行基盤の理由の code にする。
func podObservation(pod *corev1.Pod) model.InstanceObservation {
	observed := model.InstanceObservation{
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
			observed.Problems = append(observed.Problems, model.InstanceProblem{Code: sharedmodel.ReasonUnschedulable})
		}
	}
	if pod.Status.Reason == "Evicted" {
		observed.Problems = append(observed.Problems, model.InstanceProblem{Code: sharedmodel.ReasonEvicted, At: podbase.LastTransition(pod)})
	}
	for index := range pod.Status.ContainerStatuses {
		status := &pod.Status.ContainerStatuses[index]
		if running := status.State.Running; running != nil && running.StartedAt.After(observed.StartedAt) {
			observed.StartedAt = running.StartedAt.Time
		}
		observed.Problems = append(observed.Problems, containerProblems(status, podbase.KilledMeansOOM(pod, status.Name))...)
		if terminated := status.State.Terminated; terminated != nil {
			code := int(terminated.ExitCode)
			observed.ExitCode, observed.ExitedAt, observed.Message = &code, terminated.FinishedAt.Time, containerMessage(terminated)
		}
	}
	return observed
}

// containerMessage は、コンテナが自分で書いた終了メッセージを返す。
// 起動できなかった(StartError)、様子が分からなくなった(ContainerStatusUnknown)などでは、kubelet やランタイムが
// 同じ欄に内部のエラーの文を入れるので、プロセスが動いて終わったと分かる理由のときだけ使う。
func containerMessage(terminated *corev1.ContainerStateTerminated) string {
	switch terminated.Reason {
	case "Completed", "Error", "OOMKilled":
		return terminated.Message
	default:
		return ""
	}
}

// containerProblems は、コンテナの今の待ち(waiting)と、今と前回の終了(terminated)から、問題を取り出す。
// 前回の終了も見るのは、再起動を待っている間は、今の状態が待ちになり、終了の理由(OOMKilled など)が前回の方にしか残らないため。
func containerProblems(status *corev1.ContainerStatus, killedIsOOM bool) []model.InstanceProblem {
	var problems []model.InstanceProblem
	if waiting := status.State.Waiting; waiting != nil {
		if code := waitingCode(waiting.Reason); code != "" {
			problems = append(problems, model.InstanceProblem{Code: code})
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
		problems = append(problems, model.InstanceProblem{Code: code, At: terminated.FinishedAt.Time})
	}
	return problems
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
