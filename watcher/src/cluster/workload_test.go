package cluster

import (
	"errors"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clienttesting "k8s.io/client-go/testing"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

// testWorkload は、namespace t-abc の、web という名前の Workload。
func testWorkload() model.Workload {
	return model.Workload{ID: "w-1", TenantID: "abc", Name: "web", Count: 2, SpecVersion: 1}
}

// deployment は、Workload の Deployment を作る。
func deployment(workloadID string, replicas int32, specVersion string) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "t-abc", Generation: 4, Labels: map[string]string{sharedmodel.LabelWorkloadID: workloadID}},
		Spec: appsv1.DeploymentSpec{Replicas: &replicas, Template: corev1.PodTemplateSpec{
			ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{sharedmodel.LabelSpecVersion: specVersion}},
		}},
		Status: appsv1.DeploymentStatus{ObservedGeneration: 3, Replicas: 2, UpdatedReplicas: 2, AvailableReplicas: 1},
	}
}

// pod は、Workload の Pod を作る。
func pod(name, workloadID string, ready, terminating bool) *corev1.Pod {
	status := corev1.ConditionFalse
	if ready {
		status = corev1.ConditionTrue
	}
	result := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "t-abc", Labels: map[string]string{sharedmodel.LabelWorkloadID: workloadID}},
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
				DeploymentFound: true, Generation: 4, ObservedGeneration: 3, SpecReplicas: 2, TemplateSpecVersion: 1,
				Replicas: 2, UpdatedReplicas: 2, AvailableReplicas: 1, PodCount: 3, ReadyPodCount: 1,
			}},
		{"別の Workload の Pod は数えない", []runtime.Object{pod("a", "other", true, false)}, model.WorkloadObservation{}},
		{"版のラベルが読めなければ 0", []runtime.Object{deployment("w-1", 0, "x")},
			model.WorkloadObservation{DeploymentFound: true, Generation: 4, ObservedGeneration: 3, Replicas: 2, UpdatedReplicas: 2, AvailableReplicas: 1}},
		{"持ち主(workload-id)の違う Deployment は、無いものとして扱う", []runtime.Object{deployment("other", 2, "1")}, model.WorkloadObservation{}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			client, clientset := newTestClient(testCase.objects...)
			got, err := client.ObserveWorkload(test.Context(), testWorkload())
			if err != nil {
				test.Fatal(err)
			}
			if got != testCase.want {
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
