package cluster

import (
	"context"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes/fake"

	"github.com/launchs-org/shared/kube"
)

// TestStart は、Start がキャッシュを読み込んでから戻り、
// その後の確認では API を呼ばずにキャッシュを使うことを確認する。
// あわせて、ID のラベルが無いリソースはキャッシュしないことを確認する。
func TestStart(test *testing.T) {
	deployment := testDeployment(1)
	own := kubeDeployment(deployment, deployment.ID.String(), 1)
	unmanaged := kubeDeployment(testDeployment(1), "", 1)
	unmanaged.Name = "unmanaged"
	unmanaged.Labels = nil

	clientset := fake.NewClientset(own, unmanaged)
	client, err := newClient(kube.NewClientFromClientset(clientset, "fake"))
	if err != nil {
		test.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.Start(ctx); err != nil {
		test.Fatal(err)
	}
	callsAfterStart := len(clientset.Actions())

	exists, err := client.Exists(ctx, deployment)
	if err != nil || !exists || len(clientset.Actions()) != callsAfterStart {
		test.Fatalf("err = %v, exists = %v, 追加の API 呼び出し = %d", err, exists, len(clientset.Actions())-callsAfterStart)
	}

	cachedNames := []string{}
	cached, err := client.deployments.List(everything())
	if err != nil {
		test.Fatal(err)
	}
	for _, item := range cached {
		cachedNames = append(cachedNames, item.Name)
	}
	if len(cachedNames) != 1 || cachedNames[0] != deployment.Name {
		test.Fatalf("キャッシュの中身 = %v", cachedNames)
	}
}

// TestStartCanceled は、キャッシュを読み込めないまま ctx が終わるとエラーを返すことを確認する。
// (watcher は読み込み前に監視を始めてはいけない)
func TestStartCanceled(test *testing.T) {
	client, err := newClient(kube.NewClientFromClientset(fake.NewClientset(), "fake"))
	if err != nil {
		test.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := client.Start(ctx); err == nil {
		test.Fatal("キャンセル済みなのにエラーにならない")
	}
}
