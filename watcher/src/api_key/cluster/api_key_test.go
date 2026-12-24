package cluster

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/launchs-org/shared/kube"

	corev1 "k8s.io/api/core/v1"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/api_key/model"
)

// TestClient_VersionRunning は、消えている途中の Pod も残っているとみなし、終わった Pod と別の版は数えないことを確かめる。
func TestClient_VersionRunning(test *testing.T) {
	cases := []struct {
		name        string
		version     string
		terminating bool
		phase       corev1.PodPhase
		want        bool
	}{
		{name: "その版が動いている", version: "1", want: true},
		{name: "その版が消えている途中", version: "1", terminating: true, want: true},
		{name: "別の版だけ", version: "2"},
		{name: "その版は終わっている", version: "1", phase: corev1.PodFailed},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			instance := pod("a", "w-1", true, testCase.terminating)
			instance.Labels[sharedmodel.LabelSpecVersion] = testCase.version
			instance.Status.Phase = testCase.phase
			client, _ := newTestClient(instance)
			got, err := client.VersionRunning(test.Context(), model.StaleKey{WorkloadID: "w-1", TenantID: "abc", SpecVersion: 1})
			if err != nil || got != testCase.want {
				test.Errorf("%v のはずが %v、%v でした", testCase.want, got, err)
			}
		})
	}
}

// newTestClient は、client-go の偽物につないだ Client と、その偽物を返す。
func newTestClient(objects ...runtime.Object) (*Client, *fake.Clientset) {
	clientset := fake.NewClientset(objects...)
	return &Client{Client: kube.NewClientFromClientset(clientset, "https://test")}, clientset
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
