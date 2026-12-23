package kube

import (
	"slices"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/tools/cache"
)

// fakePodHandler は、受け取った変化を記録する PodHandler の偽物。
type fakePodHandler struct {
	mutex sync.Mutex
	calls []string
}

// PodChanged は、増えたか変わったかを記録する。
func (fake *fakePodHandler) PodChanged(before, after *corev1.Pod) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	if before == nil {
		fake.calls = append(fake.calls, "増えた "+after.Name)
		return
	}
	fake.calls = append(fake.calls, "変わった "+after.Name)
}

// PodGone は、消えたことを記録する。
func (fake *fakePodHandler) PodGone(pod *corev1.Pod) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.calls = append(fake.calls, "消えた "+pod.Name)
}

// waitCall は、want を受け取るまで待つ。
func (fake *fakePodHandler) waitCall(test *testing.T, want string) {
	test.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		fake.mutex.Lock()
		found := slices.Contains(fake.calls, want)
		fake.mutex.Unlock()
		if found {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	test.Fatalf("%q を受け取るはずが %v でした", want, fake.calls)
}

// TestClient_HandlePods は、Pod の変化(今あるもの、変わったもの、消えたもの)が、順に渡ることを確かめる。
func TestClient_HandlePods(test *testing.T) {
	pod := &corev1.Pod{ObjectMeta: managed("one", "w-1")}
	clientset := fake.NewSimpleClientset(pod)
	client := NewClientFromClientset(clientset, "")
	handler := &fakePodHandler{}
	client.HandlePods(handler)
	client.StartCache(test.Context(), Pods)
	handler.waitCall(test, "増えた one")
	changed := pod.DeepCopy()
	changed.Status.Phase = corev1.PodRunning
	if _, err := clientset.CoreV1().Pods("t-1").Update(test.Context(), changed, metav1.UpdateOptions{}); err != nil {
		test.Fatal(err)
	}
	handler.waitCall(test, "変わった one")
	if err := clientset.CoreV1().Pods("t-1").Delete(test.Context(), "one", metav1.DeleteOptions{}); err != nil {
		test.Fatal(err)
	}
	handler.waitCall(test, "消えた one")

	// 変化があったことだけが、中身なしで届く
	select {
	case <-client.Changes():
	default:
		test.Error("写しが変わった合図が届くはずです")
	}

	// watch が切れている間に消えたものは、包まれて届く
	podEvents(handler).OnDelete(cache.DeletedFinalStateUnknown{Obj: &corev1.Pod{ObjectMeta: managed("missed", "w-1")}})
	handler.waitCall(test, "消えた missed")
}
