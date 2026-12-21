package cluster

import (
	"errors"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/launchs-org/runner/model"
	"github.com/launchs-org/shared/kube"
	sharedmodel "github.com/launchs-org/shared/model"
)

const (
	testTenantID   = sharedmodel.TenantID("0190a1b2-0000-7000-8000-00000000aaaa")
	testWorkloadID = sharedmodel.WorkloadID("0190a1b2-0000-7000-8000-000000000001")
)

// newPod は、Workload の Pod を作る。
func newPod(name string, workloadID sharedmodel.WorkloadID, version string, status corev1.PodStatus) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: testTenantID.Namespace(),
			Labels: map[string]string{
				sharedmodel.LabelManagedBy: sharedmodel.ManagedByValue, sharedmodel.LabelWorkloadID: workloadID.String(),
				sharedmodel.LabelSpecVersion: version,
			},
		},
		Status: status,
	}
}

// newInstanceCluster は、偽の clientset を使う InstanceCluster を作る。
func newInstanceCluster(objects ...runtime.Object) (*InstanceCluster, *fake.Clientset) {
	clientset := fake.NewSimpleClientset(objects...)
	return NewInstanceCluster(&Client{Client: kube.NewClientFromClientset(clientset, "https://fake")}), clientset
}

// TestInstanceCluster_List は、Pod の各状態から Instance の state と last_error を作り、別の Workload の Pod を含めないことを確かめる。
func TestInstanceCluster_List(test *testing.T) {
	started := metav1.NewTime(time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC))
	now := metav1.Now()
	deleting := newPod("api-deleting", testWorkloadID, "1", corev1.PodStatus{Phase: corev1.PodRunning})
	deleting.DeletionTimestamp = &now
	pods := []runtime.Object{
		newPod("api-running", testWorkloadID, "2", corev1.PodStatus{Phase: corev1.PodRunning, StartTime: &started, ContainerStatuses: []corev1.ContainerStatus{
			{Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: started}}},
		}}),
		newPod("api-crash", testWorkloadID, "2", corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{
			RestartCount:         4,
			State:                corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff", Message: "back-off 5m0s restarting failed container on node-1"}},
			LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137}},
		}}}),
		newPod("api-pending", testWorkloadID, "bad", corev1.PodStatus{Phase: corev1.PodPending}),
		deleting,
		newPod("other-1", "0190a1b2-0000-7000-8000-000000000002", "1", corev1.PodStatus{Phase: corev1.PodRunning}),
		unmanagedPod(),
	}
	cluster, _ := newInstanceCluster(pods...)

	instances, err := cluster.List(test.Context(), testTenantID, testWorkloadID)
	if err != nil {
		test.Fatal(err)
	}
	if len(instances) != 4 {
		test.Fatalf("この Workload の Pod 4 つのはずが %d 個でした", len(instances))
	}
	byID := map[string]model.Instance{}
	for _, instance := range instances {
		byID[instance.ID] = instance
	}
	if _, found := byID["other-1"]; found {
		test.Error("別の Workload の Pod が入っています")
	}
	if _, found := byID["unmanaged"]; found {
		test.Error("実行基盤の印(managed-by)が無い Pod が入っています(選択に managed-by を含めていないはずです)")
	}
	if running := byID["api-running"]; running.State != model.InstanceRunning || running.SpecVersion != 2 || running.StartedAt == nil || !running.StartedAt.Equal(started.Time) {
		test.Errorf("running のはずが %+v でした", running)
	}
	checkCrashInstance(test, byID["api-crash"])
	if pending := byID["api-pending"]; pending.State != model.InstanceStarting || pending.SpecVersion != 0 {
		test.Errorf("starting で、読めない版は 0 のはずが %+v でした", pending)
	}
	if byID["api-deleting"].State != model.InstanceTerminated {
		test.Errorf("消えている途中は terminated のはずが %v でした", byID["api-deleting"].State)
	}
	if instances[0].ID > instances[1].ID {
		test.Error("名前の順に並ぶはずです")
	}
}

// unmanagedPod は、Workload の ID のラベルはあるが、実行基盤の印(managed-by)が無い Pod を作る。
// 実行基盤が作ったものではないので、Instance として数えてはいけない。
func unmanagedPod() *corev1.Pod {
	pod := newPod("unmanaged", testWorkloadID, "1", corev1.PodStatus{Phase: corev1.PodRunning})
	delete(pod.Labels, sharedmodel.LabelManagedBy)
	return pod
}

// TestInstanceCluster_ListSelector は、Kubernetes に渡す選択に、managed-by と workload-id の両方が入ることを確かめる。
func TestInstanceCluster_ListSelector(test *testing.T) {
	cluster, clientset := newInstanceCluster(unmanagedPod())
	var selector string
	clientset.PrependReactor("list", "pods", func(action clienttesting.Action) (bool, runtime.Object, error) {
		selector = action.(clienttesting.ListAction).GetListRestrictions().Labels.String()
		return false, nil, nil
	})
	instances, err := cluster.List(test.Context(), testTenantID, testWorkloadID)
	if err != nil || len(instances) != 0 {
		test.Errorf("印の無い Pod は入らないはずが %d 個、%v でした", len(instances), err)
	}
	for _, want := range []string{sharedmodel.LabelManagedBy + "=" + sharedmodel.ManagedByValue, sharedmodel.LabelWorkloadID + "=" + testWorkloadID.String()} {
		if !strings.Contains(selector, want) {
			test.Errorf("選択に %s が含まれるはずが %q でした", want, selector)
		}
	}
}

// TestInstanceCluster_ListSorted は、Kubernetes が逆の順で返しても、名前の順に並べることを確かめる。
func TestInstanceCluster_ListSorted(test *testing.T) {
	cluster, clientset := newInstanceCluster()
	clientset.PrependReactor("list", "pods", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, &corev1.PodList{Items: []corev1.Pod{
			*newPod("api-c", testWorkloadID, "1", corev1.PodStatus{}), *newPod("api-a", testWorkloadID, "1", corev1.PodStatus{}), *newPod("api-b", testWorkloadID, "1", corev1.PodStatus{}),
		}}, nil
	})
	instances, err := cluster.List(test.Context(), testTenantID, testWorkloadID)
	if err != nil || len(instances) != 3 || instances[0].ID != "api-a" || instances[1].ID != "api-b" || instances[2].ID != "api-c" {
		test.Errorf("名前の順(a、b、c)のはずが %+v、%v でした", instances, err)
	}
}

// TestInstanceCluster_LastError は、今終わっている終了(State)を前回のもの(LastTerminationState)より先に使い、
// 正常な待ち(ContainerCreating)を入れないことを確かめる。
func TestInstanceCluster_LastError(test *testing.T) {
	cases := []struct {
		name   string
		status corev1.ContainerStatus
		want   string // 空なら nil
	}{
		{"今終わっているものと前回のものが両方あれば、今のもの", corev1.ContainerStatus{
			State:                corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "Error", ExitCode: 1}},
			LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137}},
		}, "直近の終了: Error(終了コード 1)"},
		{"前回のものだけなら、前回のもの", corev1.ContainerStatus{
			State:                corev1.ContainerState{Running: &corev1.ContainerStateRunning{}},
			LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137}},
		}, "直近の終了: OOMKilled(終了コード 137)"},
		{"正常な待ちは入れない", corev1.ContainerStatus{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ContainerCreating"}}}, ""},
		{"失敗とみなす待ちだけ", corev1.ContainerStatus{
			State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
		}, "CrashLoopBackOff"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			pod := newPod("api-1", testWorkloadID, "1", corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{testCase.status}})
			cluster, _ := newInstanceCluster(pod)
			instances, err := cluster.List(test.Context(), testTenantID, testWorkloadID)
			if err != nil || len(instances) != 1 {
				test.Fatalf("1つのはずが %d、%v でした", len(instances), err)
			}
			got := instances[0].LastError
			if (testCase.want == "") != (got == nil) || got != nil && *got != testCase.want {
				test.Errorf("%q のはずが %v でした", testCase.want, got)
			}
		})
	}
}

// TestInstanceCluster_TranslatePhase は、Pod の phase が model の言葉になり、知らない値は unknown になることを確かめる。
func TestInstanceCluster_TranslatePhase(test *testing.T) {
	cases := map[corev1.PodPhase]model.InstancePhase{
		corev1.PodPending: model.PhasePending, corev1.PodRunning: model.PhaseRunning, corev1.PodSucceeded: model.PhaseSucceeded,
		corev1.PodFailed: model.PhaseFailed, corev1.PodUnknown: model.PhaseUnknown, "Strange": model.PhaseUnknown, "": model.PhaseUnknown,
	}
	for phase, want := range cases {
		if got := translatePhase(phase); got != want {
			test.Errorf("%q は %s のはずが %s でした", phase, want, got)
		}
	}
}

// TestInstanceCluster_ListOtherNamespace は、別の Tenant の namespace の Pod を読まないことを確かめる。
func TestInstanceCluster_ListOtherNamespace(test *testing.T) {
	pod := newPod("api-1", testWorkloadID, "1", corev1.PodStatus{Phase: corev1.PodRunning})
	pod.Namespace = "t-other"
	cluster, _ := newInstanceCluster(pod)
	instances, err := cluster.List(test.Context(), testTenantID, testWorkloadID)
	if err != nil || len(instances) != 0 {
		test.Errorf("別の namespace の Pod は入らないはずが %d 個、%v でした", len(instances), err)
	}
}

// TestInstanceCluster_ListFailure は、Kubernetes の失敗が ErrClusterUnavailable になり、元のエラーの中身は応答に使われないことを確かめる。
func TestInstanceCluster_ListFailure(test *testing.T) {
	cluster, clientset := newInstanceCluster()
	clientset.PrependReactor("list", "pods", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("connection refused")
	})
	_, err := cluster.List(test.Context(), testTenantID, testWorkloadID)
	if !errors.Is(err, model.ErrClusterUnavailable) {
		test.Errorf("ErrClusterUnavailable のはずが %v でした", err)
	}
}

// TestInstanceCluster_ListReadOnly は、読むだけで、書き込みの操作をしないことを確かめる。
func TestInstanceCluster_ListReadOnly(test *testing.T) {
	cluster, clientset := newInstanceCluster(newPod("api-1", testWorkloadID, "1", corev1.PodStatus{Phase: corev1.PodRunning}))
	if _, err := cluster.List(test.Context(), testTenantID, testWorkloadID); err != nil {
		test.Fatal(err)
	}
	for _, action := range clientset.Actions() {
		if action.GetVerb() != "list" {
			test.Errorf("list だけのはずが %s でした", action.GetVerb())
		}
	}
}

// checkCrashInstance は、落ち続けている Instance が failed で、理由と終了コードが入り、Kubernetes の自由文が入らないことを確かめる。
func checkCrashInstance(test *testing.T, crash model.Instance) {
	test.Helper()
	if crash.State != model.InstanceFailed || crash.Restarts != 4 || crash.LastError == nil || *crash.LastError != "CrashLoopBackOff、直近の終了: OOMKilled(終了コード 137)" {
		test.Errorf("failed で、理由と終了コードが入るはずが %+v でした", crash)
	}
	if crash.LastError != nil && strings.Contains(*crash.LastError, "node-1") {
		test.Error("Kubernetes の自由文(message)が last_error に入っています")
	}
}
