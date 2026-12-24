package cluster

import (
	"reflect"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clienttesting "k8s.io/client-go/testing"

	sharedmodel "github.com/launchs-org/shared/model"
)

// waitingPod は、コンテナが reason で待っている Pod。
func waitingPod(reason string) *corev1.Pod {
	result := pod("a", "w-1", false, false)
	result.Status.ContainerStatuses = []corev1.ContainerStatus{{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason, Message: "秘密かもしれない自由文"}}}}
	return result
}

// terminatedPod は、前回 reason で終了したコンテナの Pod(今は待ち)。
func terminatedPod(reason string, finished time.Time) *corev1.Pod {
	result := waitingPod("CrashLoopBackOff")
	result.Status.ContainerStatuses[0].LastTerminationState = corev1.ContainerState{
		Terminated: &corev1.ContainerStateTerminated{Reason: reason, FinishedAt: metav1.NewTime(finished)},
	}
	return result
}

// TestPodObservation_Codes は、Kubernetes の理由が、実行基盤の理由の code になり、対応が無いものは入らないことを確かめる。
func TestPodObservation_Codes(test *testing.T) {
	finished := time.Date(2026, 12, 22, 11, 0, 0, 0, time.UTC)
	evicted := pod("e", "w-1", false, false)
	evicted.Status.Reason = "Evicted"
	unschedulable := pod("u", "w-1", false, false)
	unschedulable.Status.Conditions = append(unschedulable.Status.Conditions, corev1.PodCondition{Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Reason: corev1.PodReasonUnschedulable})
	cases := []struct {
		name string
		pod  *corev1.Pod
		want []string
	}{
		{"InvalidImageName", waitingPod("InvalidImageName"), []string{sharedmodel.ReasonInvalidImageName}},
		{"CreateContainerConfigError", waitingPod("CreateContainerConfigError"), []string{sharedmodel.ReasonCreateContainerConfigError}},
		{"ErrImagePull", waitingPod("ErrImagePull"), []string{sharedmodel.ReasonImagePullFailed}},
		{"ImagePullBackOff", waitingPod("ImagePullBackOff"), []string{sharedmodel.ReasonImagePullFailed}},
		{"CrashLoopBackOff", waitingPod("CrashLoopBackOff"), []string{sharedmodel.ReasonCrashLoop}},
		{"CreateContainerError", waitingPod("CreateContainerError"), []string{sharedmodel.ReasonCrashLoop}},
		{"RunContainerError", waitingPod("RunContainerError"), []string{sharedmodel.ReasonCrashLoop}},
		{"ContainerCreating は理由にしない", waitingPod("ContainerCreating"), nil},
		{"前回が OOMKilled(今は CrashLoopBackOff の待ち)なら両方", terminatedPod("OOMKilled", finished), []string{sharedmodel.ReasonCrashLoop, sharedmodel.ReasonOOMKilled}},
		{"OOM 以外の終了は crash_loop", terminatedPod("Error", finished), []string{sharedmodel.ReasonCrashLoop, sharedmodel.ReasonCrashLoop}},
		{"Evicted", evicted, []string{sharedmodel.ReasonEvicted}},
		{"Unschedulable", unschedulable, []string{sharedmodel.ReasonUnschedulable}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			var got []string
			for _, problem := range podObservation(testCase.pod).Problems {
				got = append(got, problem.Code)
			}
			if !reflect.DeepEqual(got, testCase.want) {
				test.Errorf("%v のはずが %v でした", testCase.want, got)
			}
		})
	}
	test.Run("終了した時刻が入る", func(test *testing.T) {
		if problems := podObservation(terminatedPod("OOMKilled", finished)).Problems; !problems[1].At.Equal(finished) {
			test.Errorf("終了した時刻のはずが %v でした", problems[1].At)
		}
	})
}

// killedPod は、前回、終了コード 137 と reason で終了したコンテナの Pod。
func killedPod(reason string, liveness, deleting bool) *corev1.Pod {
	result := terminatedPod(reason, time.Date(2026, 12, 22, 11, 0, 0, 0, time.UTC))
	result.Status.ContainerStatuses[0].Name = "c"
	result.Status.ContainerStatuses[0].LastTerminationState.Terminated.ExitCode = 137
	result.Spec.Containers = []corev1.Container{{Name: "c"}}
	if liveness {
		result.Spec.Containers[0].LivenessProbe = &corev1.Probe{}
	}
	if deleting {
		now := metav1.NewTime(time.Now())
		result.DeletionTimestamp = &now
	}
	return result
}

// TestPodObservation_Killed は、終了コード 137 を、liveness が無く、消えている途中でも、追い出されたのでもないときだけ
// oom_killed とみなすことを確かめる。
func TestPodObservation_Killed(test *testing.T) {
	evicted := killedPod("Error", false, false)
	evicted.Status.Reason = "Evicted"
	nodeShutdown := killedPod("Error", false, false)
	nodeShutdown.Status.Phase = corev1.PodFailed
	jobPod := killedPod("Error", false, false)
	jobPod.Status.Phase, jobPod.Spec.RestartPolicy = corev1.PodFailed, corev1.RestartPolicyNever
	cases := []struct {
		name string
		pod  *corev1.Pod
		want string
	}{
		{"job の Pod は Failed でも oom_killed", jobPod, sharedmodel.ReasonOOMKilled},
		{"OOMKilled はそのまま", killedPod("OOMKilled", true, true), sharedmodel.ReasonOOMKilled},
		{"137 で Error、liveness 無しは oom_killed", killedPod("Error", false, false), sharedmodel.ReasonOOMKilled},
		{"137 で Error、liveness 有りは crash_loop", killedPod("Error", true, false), sharedmodel.ReasonCrashLoop},
		{"137 で Error、消えている途中は crash_loop", killedPod("Error", false, true), sharedmodel.ReasonCrashLoop},
		{"137 で Error、追い出された Pod は crash_loop", evicted, sharedmodel.ReasonCrashLoop},
		{"137 で Error、失敗で終わった Pod(ノードの停止など)は crash_loop", nodeShutdown, sharedmodel.ReasonCrashLoop},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			problems := podObservation(testCase.pod).Problems
			if got := problems[len(problems)-1].Code; got != testCase.want {
				test.Errorf("%s のはずが %s でした", testCase.want, got)
			}
		})
	}
	test.Run("終了コード 1 は crash_loop", func(test *testing.T) {
		result := killedPod("Error", false, false)
		result.Status.ContainerStatuses[0].LastTerminationState.Terminated.ExitCode = 1
		problems := podObservation(result).Problems
		if got := problems[len(problems)-1].Code; got != sharedmodel.ReasonCrashLoop {
			test.Errorf("crash_loop のはずが %s でした", got)
		}
	})
}

// TestPodObservation_Fields は、版、再起動の回数の注釈、準備の時刻、動き始めた時刻を読むことを確かめる。
func TestPodObservation_Fields(test *testing.T) {
	ready := time.Date(2026, 12, 22, 11, 59, 0, 0, time.UTC)
	started := time.Date(2026, 12, 22, 11, 58, 0, 0, time.UTC)
	result := pod("a", "w-1", true, false)
	result.Labels[sharedmodel.LabelSpecVersion] = "3"
	result.Annotations = map[string]string{sharedmodel.AnnotationRestartGeneration: "4"}
	result.Status.Conditions[0].LastTransitionTime = metav1.NewTime(ready)
	result.Status.ContainerStatuses = []corev1.ContainerStatus{{State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: metav1.NewTime(started)}}}}
	got := podObservation(result)
	if got.SpecVersion != 3 || got.RestartGeneration != 4 || !got.Ready || !got.ReadySince.Equal(ready) || !got.StartedAt.Equal(started) || got.Deleting {
		test.Errorf("版 3、再起動 4、準備と動き始めの時刻のはずが %+v でした", got)
	}
	result.Status.Conditions = append(result.Status.Conditions, corev1.PodCondition{Type: corev1.PodScheduled, Status: corev1.ConditionTrue, LastTransitionTime: metav1.NewTime(started)})
	if placed := podObservation(result); !placed.PlacedAt.Equal(started) {
		test.Errorf("ノードに置かれた時刻のはずが %v でした", placed.PlacedAt)
	}
	if bare := podObservation(pod("b", "w-1", false, false)); bare.RestartGeneration != -1 || bare.Ready || !bare.StartedAt.IsZero() {
		test.Errorf("注釈が無ければ -1、準備できていなければ Ready は false のはずが %+v でした", bare)
	}
}

// TestDeployment_Problem は、Deployment の条件から、上限超過と作成の失敗を見分け、消す側の失敗は見ないことを確かめる。
func TestDeployment_Problem(test *testing.T) {
	condition := func(reason, message string, status corev1.ConditionStatus) *appsv1.Deployment {
		result := deployment("w-1", 2, "1")
		result.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentReplicaFailure, Status: status, Reason: reason, Message: message}}
		return result
	}
	cases := []struct {
		name       string
		deployment *appsv1.Deployment
		want       string
	}{
		{"条件が無ければ空", deployment("w-1", 2, "1"), ""},
		{"FailedCreate で exceeded quota なら quota_exceeded", condition("FailedCreate", `pods "web" is forbidden: exceeded quota: launchs-tenant`, corev1.ConditionTrue), sharedmodel.ReasonQuotaExceeded},
		{"FailedCreate でそれ以外なら create_failed", condition("FailedCreate", "何かの失敗", corev1.ConditionTrue), sharedmodel.ReasonCreateFailed},
		{"FailedDelete は見ない", condition("FailedDelete", "x", corev1.ConditionTrue), ""},
		{"条件が False なら見ない", condition("FailedCreate", "x", corev1.ConditionFalse), ""},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := deploymentProblem(testCase.deployment); got != testCase.want {
				test.Errorf("%q のはずが %q でした", testCase.want, got)
			}
		})
	}
}

// TestClient_ObserveWorkloadPods は、Pod の中身が様子に入ることと、Deployment のひな形の再起動の回数を読むことを確かめる。
func TestClient_ObserveWorkloadPods(test *testing.T) {
	template := deployment("w-1", 2, "2")
	template.Spec.Template.Annotations = map[string]string{sharedmodel.AnnotationRestartGeneration: "5"}
	client, _ := newTestClient(template, waitingPod("ImagePullBackOff"))
	got, err := client.ObserveWorkload(test.Context(), testWorkload())
	if err != nil {
		test.Fatal(err)
	}
	if got.TemplateRestartGeneration != 5 || len(got.Instances) != 1 || got.Instances[0].Problems[0].Code != sharedmodel.ReasonImagePullFailed {
		test.Errorf("再起動 5 と、Pod の理由が読めるはずが %+v でした", got)
	}
}

// TestClient_ObserveFailedPods は、失敗で終わった Pod だけを、上限つきで、条件を付けて読むことと、読むだけであることを確かめる。
func TestClient_ObserveFailedPods(test *testing.T) {
	failedOne := finished("a", corev1.PodFailed)
	failedOne.Status.Reason = "Evicted"
	other := finished("b", corev1.PodFailed)
	other.Labels[sharedmodel.LabelWorkloadID] = "other"
	client, clientset := newTestClient(failedOne, other, finished("c", corev1.PodSucceeded), pod("d", "w-1", true, false))
	var sent clienttesting.ListAction
	clientset.PrependReactor("list", "pods", func(action clienttesting.Action) (bool, runtime.Object, error) {
		sent = action.(clienttesting.ListAction)
		return false, nil, nil
	})
	pods, err := client.ObserveFailedInstances(test.Context(), testWorkload())
	if err != nil {
		test.Fatal(err)
	}
	if len(pods) != 1 || pods[0].Problems[0].Code != sharedmodel.ReasonEvicted {
		test.Errorf("この Workload の失敗した Pod だけ(evicted)のはずが %+v でした", pods)
	}
	if sent.GetListRestrictions().Fields.String() != "status.phase=Failed" {
		test.Errorf("失敗した Pod だけを読む条件のはずが %q でした", sent.GetListRestrictions().Fields.String())
	}
	for _, action := range clientset.Actions() {
		if action.GetVerb() != "list" {
			test.Errorf("読むだけのはずが %s でした", action.GetVerb())
		}
	}
	test.Run("読めなければ失敗を返す", func(test *testing.T) {
		client, clientset := newTestClient()
		clientset.PrependReactor("list", "pods", func(clienttesting.Action) (bool, runtime.Object, error) { return true, nil, ErrNotOwned })
		if _, err := client.ObserveFailedInstances(test.Context(), testWorkload()); err == nil {
			test.Error("失敗を返すはずです")
		}
	})
}
