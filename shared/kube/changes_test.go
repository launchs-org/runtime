package kube

import (
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/tools/cache"

	"github.com/launchs-org/shared/model"
)

// fakeChangeSink は、受け取ったものを順に渡す ChangeSink の偽物。
type fakeChangeSink chan model.Change

// Add は、受け取ったものを通路に入れる。
func (fake fakeChangeSink) Add(change model.Change) { fake <- change }

// next は、次に受け取ったものを返す。
func (fake fakeChangeSink) next(test *testing.T) model.Change {
	test.Helper()
	select {
	case change := <-fake:
		return change
	case <-time.After(10 * time.Second):
		test.Fatal("変化を受け取れません")
		return model.Change{}
	}
}

// TestClient_NotifyChanges は、今あるもの、変わったもの、消えたものが、Kubernetes の種類ではなく実行基盤の種類と ID で届くことを確かめる。
func TestClient_NotifyChanges(test *testing.T) {
	const id = "0190a1b2-0000-7000-8000-000000000001"
	want := model.Change{Kind: model.ChangeWorkload, ID: id}
	pod := &corev1.Pod{ObjectMeta: managed("one", id)}
	clientset := fake.NewSimpleClientset(pod)
	client, sink := NewClientFromClientset(clientset, ""), make(fakeChangeSink, 10)
	client.NotifyChanges(sink)
	client.StartCache(test.Context(), Pods)
	if got := sink.next(test); got != want {
		test.Errorf("今あるものは %v のはずが %v でした", want, got)
	}
	changed := pod.DeepCopy()
	changed.Status.Phase = corev1.PodRunning
	if _, err := clientset.CoreV1().Pods("t-1").Update(test.Context(), changed, metav1.UpdateOptions{}); err != nil {
		test.Fatal(err)
	}
	if got := sink.next(test); got != want {
		test.Errorf("変わったものは %v のはずが %v でした", want, got)
	}
	if err := clientset.CoreV1().Pods("t-1").Delete(test.Context(), "one", metav1.DeleteOptions{}); err != nil {
		test.Fatal(err)
	}
	if got := sink.next(test); got != want {
		test.Errorf("消えたものは %v のはずが %v でした", want, got)
	}
}

// TestClient_NotifyChangesLabels は、ラベルから一番細かい種類を選び、ID の読めないものを捨てることを確かめる。
func TestClient_NotifyChangesLabels(test *testing.T) {
	const tenant, other = "0190a1b2-0000-7000-8000-0000000000aa", "0190a1b2-0000-7000-8000-0000000000bb"
	cases := []struct {
		name   string
		labels map[string]string
		want   model.Change
		found  bool
	}{
		{"Tenant だけ", map[string]string{model.LabelTenantID: tenant}, model.Change{Kind: model.ChangeTenant, ID: tenant}, true},
		{"Volume", map[string]string{model.LabelTenantID: tenant, model.LabelVolumeID: other}, model.Change{Kind: model.ChangeVolume, ID: other}, true},
		{"Route", map[string]string{model.LabelTenantID: tenant, model.LabelRouteID: other}, model.Change{Kind: model.ChangeRoute, ID: other}, true},
		{"UUID でない ID", map[string]string{model.LabelTenantID: tenant, model.LabelWorkloadID: "x"}, model.Change{}, false},
		{"ラベルが無い", nil, model.Change{}, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			// watch が切れている間に消えたものは、包まれて届く
			item := cache.DeletedFinalStateUnknown{Obj: &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Labels: testCase.labels}}}
			got, found := changeOf(lastSeen(item))
			if found != testCase.found || (found && got != testCase.want) {
				test.Errorf("%v(%v)のはずが %v(%v)でした", testCase.want, testCase.found, got, found)
			}
		})
	}
}
