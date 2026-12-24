package cluster

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes/fake"

	"github.com/launchs-org/shared/kube"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clienttesting "k8s.io/client-go/testing"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/workload/model"
)

// testWorkload は、namespace t-abc の、web という名前の Workload。
func testWorkload() model.Workload {
	return model.Workload{ID: "w-1", TenantID: "abc", Name: "web", Count: 2, SpecVersion: 1}
}

// deployment は、Workload の Deployment を作る。
func deployment(workloadID string, replicas int32, specVersion string) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "t-abc", Generation: 4, Labels: workloadLabels(workloadID)},
		Spec: appsv1.DeploymentSpec{Replicas: &replicas, Template: corev1.PodTemplateSpec{
			ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{sharedmodel.LabelSpecVersion: specVersion}},
		}},
		Status: appsv1.DeploymentStatus{ObservedGeneration: 3, Replicas: 2, UpdatedReplicas: 2, AvailableReplicas: 1},
	}
}

// workloadLabels は、実行基盤が付ける、Workload のものの印のラベル。
func workloadLabels(workloadID string) map[string]string {
	return map[string]string{sharedmodel.LabelManagedBy: sharedmodel.ManagedByValue, sharedmodel.LabelWorkloadID: workloadID}
}

// pod は、Workload の Pod を作る。
func pod(name, workloadID string, ready, terminating bool) *corev1.Pod {
	status := corev1.ConditionFalse
	if ready {
		status = corev1.ConditionTrue
	}
	result := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "t-abc", Labels: workloadLabels(workloadID)},
		Status:     corev1.PodStatus{Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: status}}},
	}
	if terminating {
		now := metav1.NewTime(time.Now())
		result.DeletionTimestamp = &now
	}
	return result
}

// TestClient_ObserveWorkload は、Deployment と Pod の数を読み分けることと、読むだけであることを確かめる。
func TestClient_ObserveWorkload(test *testing.T) {
	cases := []struct {
		name    string
		objects []runtime.Object
		want    model.WorkloadObservation
	}{
		{"何も無い", nil, model.WorkloadObservation{}},
		{"Deployment の数と、版を読む。Pod は準備できたものと、消えている途中のものを分ける",
			[]runtime.Object{deployment("w-1", 2, "1"), pod("a", "w-1", true, false), pod("b", "w-1", false, false), pod("c", "w-1", true, true)},
			model.WorkloadObservation{
				Found: true, Generation: 4, ObservedGeneration: 3, DesiredInstances: 2, TemplateSpecVersion: 1, TemplateRestartGeneration: -1,
				TotalInstances: 2, UpdatedInstances: 2, AvailableInstances: 1, InstanceCount: 3, ReadyInstanceCount: 1,
			}},
		{"別の Workload の Pod は数えない", []runtime.Object{pod("a", "other", true, false)}, model.WorkloadObservation{}},
		{"版のラベルが読めなければ 0", []runtime.Object{deployment("w-1", 0, "x")},
			model.WorkloadObservation{Found: true, Generation: 4, ObservedGeneration: 3, TemplateRestartGeneration: -1, TotalInstances: 2, UpdatedInstances: 2, AvailableInstances: 1}},
		{"終わった Pod(失敗、成功)は数えない", []runtime.Object{finished("a", corev1.PodFailed), finished("b", corev1.PodSucceeded), pod("c", "w-1", true, false)},
			model.WorkloadObservation{InstanceCount: 1, ReadyInstanceCount: 1}},
		{"managed-by の無い Pod は数えない", []runtime.Object{unmarked("a")}, model.WorkloadObservation{}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			client, clientset := newTestClient(testCase.objects...)
			got, err := client.ObserveWorkload(test.Context(), testWorkload())
			if err != nil {
				test.Fatal(err)
			}
			got.Instances = nil // Pod の中身は、別のテストで確かめる
			if !reflect.DeepEqual(got, testCase.want) {
				test.Errorf("%+v のはずが %+v でした", testCase.want, got)
			}
			for _, action := range clientset.Actions() {
				if action.GetVerb() != "get" && action.GetVerb() != "list" {
					test.Errorf("読むだけのはずが %s %s でした", action.GetVerb(), action.GetResource().Resource)
				}
				if resource := action.GetResource().Resource; resource != "deployments" && resource != "pods" {
					test.Errorf("Deployment と Pod だけを読むはずが %s でした", resource)
				}
			}
		})
	}
}

// finished は、終わった(失敗か成功の)Pod を作る。
func finished(name string, phase corev1.PodPhase) *corev1.Pod {
	result := pod(name, "w-1", false, false)
	result.Status.Phase = phase
	return result
}

// unmarked は、workload-id は合うが、managed-by の印が無い Pod を作る。
func unmarked(name string) *corev1.Pod {
	result := pod(name, "w-1", true, false)
	delete(result.Labels, sharedmodel.LabelManagedBy)
	return result
}

// TestClient_ObserveWorkloadForeign は、持ち主の違う Deployment を、無いものとして扱わず、失敗にすることを確かめる。
func TestClient_ObserveWorkloadForeign(test *testing.T) {
	cases := []struct {
		name   string
		mutate func(deployment *appsv1.Deployment)
	}{
		{"workload-id が違う", func(deployment *appsv1.Deployment) { deployment.Labels[sharedmodel.LabelWorkloadID] = "other" }},
		{"managed-by が無い", func(deployment *appsv1.Deployment) { delete(deployment.Labels, sharedmodel.LabelManagedBy) }},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			foreign := deployment("w-1", 2, "1")
			testCase.mutate(foreign)
			client, _ := newTestClient(foreign)
			if _, err := client.ObserveWorkload(test.Context(), testWorkload()); !errors.Is(err, ErrNotOwned) {
				test.Errorf("ErrNotOwned のはずが %v でした", err)
			}
		})
	}
}

// TestClient_ObserveWorkloadErrors は、読めなかったとき(NotFound 以外)に失敗を返すことを確かめる。
func TestClient_ObserveWorkloadErrors(test *testing.T) {
	for _, resource := range []string{"deployments", "pods"} {
		test.Run(resource+"が読めなければ失敗を返す(削除の完了と取り違えない)", func(test *testing.T) {
			client, clientset := newTestClient()
			clientset.PrependReactor("*", resource, func(clienttesting.Action) (bool, runtime.Object, error) {
				return true, nil, errors.New("API サーバーに届きません")
			})
			if _, err := client.ObserveWorkload(test.Context(), testWorkload()); err == nil {
				test.Error("失敗を返すはずです")
			}
		})
	}
}

// TestClient_ObserveWorkloadFieldSelector は、Pod の一覧に、終わった Pod を除く条件(FieldSelector)を付けて送ることを確かめる。
// 偽の clientset は条件を見ないので、送った条件を reactor で確かめる。
func TestClient_ObserveWorkloadFieldSelector(test *testing.T) {
	client, clientset := newTestClient()
	var sent string
	clientset.PrependReactor("list", "pods", func(action clienttesting.Action) (bool, runtime.Object, error) {
		sent = action.(clienttesting.ListAction).GetListRestrictions().Fields.String()
		return false, nil, nil
	})
	if _, err := client.ObserveWorkload(test.Context(), testWorkload()); err != nil {
		test.Fatal(err)
	}
	if sent != "status.phase!=Failed,status.phase!=Succeeded" {
		test.Errorf("終わった Pod を除く条件のはずが %q でした", sent)
	}
}

// newTestClient は、client-go の偽物につないだ Client と、その偽物を返す。
func newTestClient(objects ...runtime.Object) (*Client, *fake.Clientset) {
	clientset := fake.NewClientset(objects...)
	return &Client{Client: kube.NewClientFromClientset(clientset, "https://test")}, clientset
}
