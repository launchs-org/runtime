package kube

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tracenoop "go.opentelemetry.io/otel/trace/noop"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/launchs-org/shared/model"
)

// managed は、印の付いた ObjectMeta。
func managed(name, workload string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Name: name, Namespace: "t-1", Labels: map[string]string{model.LabelManagedBy: model.ManagedByValue, model.LabelWorkloadID: workload}}
}

// startedCache は、写しを読み終わった Client と、API の呼び出しを記録する偽物を返す。
func startedCache(test *testing.T, clientset *fake.Clientset) *Client {
	test.Helper()
	client := NewClientFromClientset(clientset, "")
	client.StartCache(test.Context(), Deployments, Pods)
	deadline := time.Now().Add(10 * time.Second)
	for _, resource := range []Resource{Deployments, Pods} {
		for !client.cache.informers[resource].HasSynced() {
			if time.Now().After(deadline) {
				test.Fatal("写しができません")
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	clientset.ClearActions()
	return client
}

// reads は、API を読んだ回数を返す(watch は除く)。
func reads(clientset *fake.Clientset) int {
	count := 0
	for _, action := range clientset.Actions() {
		if action.GetVerb() == "get" || action.GetVerb() == "list" {
			count++
		}
	}
	return count
}

// TestCache_Get は、写しにあれば API を読まないこと、無ければ API に聞くこと、印の無い context では必ず API を読むことを確かめる。
func TestCache_Get(test *testing.T) {
	clientset := fake.NewSimpleClientset(&appsv1.Deployment{ObjectMeta: managed("web", "w")})
	client := startedCache(test, clientset)
	get := func(ctx context.Context, name string) (*appsv1.Deployment, error) {
		return client.Clientset().AppsV1().Deployments("t-1").Get(ctx, name, metav1.GetOptions{})
	}
	err := model.CachedFirst(test.Context(), func(ctx context.Context) error {
		found, err := get(ctx, "web")
		if err != nil || reads(clientset) != 0 {
			test.Errorf("写しから読むはずが、API を %d 回読みました(%v)", reads(clientset), err)
			return err
		}
		found.Labels["changed"] = "yes" // 渡した先で変えても、写しは変わらない
		if again, err := get(ctx, "web"); err != nil || again.Labels["changed"] != "" {
			test.Errorf("複製を返すはずが %v、%v でした", again.Labels, err)
		}
		if _, err := get(ctx, "missing"); err == nil || reads(clientset) != 1 {
			test.Errorf("写しに無ければ API に聞くはずが %d 回、%v でした", reads(clientset), err)
		}
		return nil
	})
	if err != nil {
		test.Fatal(err)
	}
	if _, err := get(test.Context(), "web"); err != nil || reads(clientset) != 2 {
		test.Errorf("印の無い context では API を読むはずが %d 回、%v でした", reads(clientset), err)
	}
}

// TestCache_List は、ラベル、項目、件数で絞ることと、写しで答えられない条件では API を読むことを確かめる。
func TestCache_List(test *testing.T) {
	pod := func(name, workload string, phase corev1.PodPhase) *corev1.Pod {
		return &corev1.Pod{ObjectMeta: managed(name, workload), Status: corev1.PodStatus{Phase: phase}}
	}
	clientset := fake.NewSimpleClientset(pod("a", "w", corev1.PodRunning), pod("b", "w", corev1.PodFailed), pod("c", "other", corev1.PodRunning), pod("d", "w", corev1.PodFailed))
	client := startedCache(test, clientset)
	cases := []struct {
		name    string
		options metav1.ListOptions
		want    int
		reads   int
	}{
		{name: "ラベルで絞る", options: metav1.ListOptions{LabelSelector: model.LabelWorkloadID + "=w"}, want: 3},
		{name: "終わった Pod を除く", options: metav1.ListOptions{LabelSelector: model.LabelWorkloadID + "=w", FieldSelector: "status.phase!=Failed,status.phase!=Succeeded"}, want: 1},
		{name: "件数を区切る", options: metav1.ListOptions{FieldSelector: "status.phase==Failed", Limit: 1}, want: 1},
		{name: "知らない項目なら API を読む", options: metav1.ListOptions{FieldSelector: "spec.nodeName=x"}, want: 4, reads: 1},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			clientset.ClearActions()
			err := model.CachedFirst(test.Context(), func(ctx context.Context) error {
				pods, err := client.Clientset().CoreV1().Pods("t-1").List(ctx, testCase.options)
				if err == nil && len(pods.Items) != testCase.want {
					test.Errorf("%d 個のはずが %d 個でした", testCase.want, len(pods.Items))
				}
				return err
			})
			if err != nil || reads(clientset) != testCase.reads {
				test.Errorf("API を %d 回読むはずが %d 回、%v でした", testCase.reads, reads(clientset), err)
			}
		})
	}
}

// TestCache_NotStarted は、写しを作る前は、API を読むことを確かめる。
func TestCache_NotStarted(test *testing.T) {
	clientset := fake.NewSimpleClientset(&appsv1.Deployment{ObjectMeta: managed("web", "w")})
	client := NewClientFromClientset(clientset, "")
	err := model.CachedFirst(test.Context(), func(ctx context.Context) error {
		_, err := client.Clientset().AppsV1().Deployments("t-1").Get(ctx, "web", metav1.GetOptions{})
		return err
	})
	if err != nil || reads(clientset) != 1 {
		test.Errorf("API を読むはずが %d 回、%v でした", reads(clientset), err)
	}
}

// TestCache_RefusesWrites は、写しを読んだ判断のままでは、どの書き込みも API サーバーに届かず、やり直しで届くことを確かめる。
func TestCache_RefusesWrites(test *testing.T) {
	var mutex sync.Mutex
	var received []string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		mutex.Lock()
		received = append(received, request.Method)
		mutex.Unlock()
		writer.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(writer).Encode(map[string]any{"kind": "ConfigMap", "apiVersion": "v1", "metadata": map[string]any{"name": "x"}}) // 書く失敗は検証側で分かる
	}))
	test.Cleanup(server.Close)
	test.Setenv("KUBECONFIG", writeKubeconfig(test, server.URL, strings.Repeat("t", 20)))
	client, err := NewClient("", tracenoop.NewTracerProvider())
	if err != nil {
		test.Fatal(err)
	}
	api := client.Clientset().CoreV1().ConfigMaps("t-1")
	writes := map[string]func(ctx context.Context) error{
		http.MethodPost: func(ctx context.Context) error {
			_, err := api.Create(ctx, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "x"}}, metav1.CreateOptions{})
			return err
		},
		http.MethodPut: func(ctx context.Context) error {
			_, err := api.Update(ctx, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "x"}}, metav1.UpdateOptions{})
			return err
		},
		http.MethodDelete: func(ctx context.Context) error { return api.Delete(ctx, "x", metav1.DeleteOptions{}) },
	}
	for method, write := range writes {
		received = nil
		var outcomes []bool // 断られたか
		err := model.CachedFirst(test.Context(), func(ctx context.Context) error {
			err := write(ctx)
			outcomes = append(outcomes, errors.Is(err, model.ErrNeedLive))
			return err
		})
		if err != nil || !slices.Equal(outcomes, []bool{true, false}) || !slices.Equal(received, []string{method}) {
			test.Errorf("%s は、1回目は断られ、2回目だけ届くはずが、%v、%v、%v でした", method, outcomes, received, err)
		}
	}
}

// TestCache_ListAllNamespaces は、全 namespace の一覧を、印の付いたものだけを求めるときに限って、写しから答えることを確かめる。
func TestCache_ListAllNamespaces(test *testing.T) {
	stranger := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "stranger", Namespace: "other"}}
	clientset := fake.NewSimpleClientset(&corev1.Pod{ObjectMeta: managed("web", "w")}, stranger)
	client := startedCache(test, clientset)
	for _, testCase := range []struct {
		selector  string
		wantCount int
		wantReads int
	}{{managedSelector, 1, 0}, {"", 2, 1}} {
		clientset.ClearActions()
		err := model.CachedFirst(test.Context(), func(ctx context.Context) error {
			pods, err := client.Clientset().CoreV1().Pods(metav1.NamespaceAll).List(ctx, metav1.ListOptions{LabelSelector: testCase.selector})
			if err == nil && len(pods.Items) != testCase.wantCount {
				test.Errorf("条件 %q で %d 件のはずが %d 件でした", testCase.selector, testCase.wantCount, len(pods.Items))
			}
			return err
		})
		if err != nil || reads(clientset) != testCase.wantReads {
			test.Errorf("条件 %q で API を %d 回読むはずが %d 回でした(%v)", testCase.selector, testCase.wantReads, reads(clientset), err)
		}
	}
}
