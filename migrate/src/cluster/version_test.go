package cluster

import (
	"errors"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/version"
	fakediscovery "k8s.io/client-go/discovery/fake"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/launchs-org/shared/kube"
)

// newTestClient は、偽の Kubernetes につながる Client を作る。configure で偽の応答を決める。
func newTestClient(test *testing.T, configure func(*fakediscovery.FakeDiscovery)) *Client {
	test.Helper()
	clientset := fake.NewClientset()
	discovery, ok := clientset.Discovery().(*fakediscovery.FakeDiscovery)
	if !ok {
		test.Fatal("偽の Discovery を取り出せません")
	}
	configure(discovery)
	return &Client{Client: kube.NewClientFromClientset(clientset, "https://fake")}
}

func TestClient_KubernetesVersion(test *testing.T) {
	test.Run("/version の gitVersion を返す", func(test *testing.T) {
		client := newTestClient(test, func(discovery *fakediscovery.FakeDiscovery) {
			// major と minor は "34+" のように数字でない文字が付くことがあるが、gitVersion だけを見る
			discovery.FakedServerVersion = &version.Info{Major: "1", Minor: "34+", GitVersion: "v1.34.1+k3s1"}
		})
		got, err := client.KubernetesVersion(test.Context())
		if err != nil || got != "v1.34.1+k3s1" {
			test.Errorf("v1.34.1+k3s1 のはずが %q(%v)でした", got, err)
		}
	})

	test.Run("/version が失敗したら、何をしていたかを付けたエラーを返す", func(test *testing.T) {
		cause := errors.New("つながらない")
		client := newTestClient(test, func(discovery *fakediscovery.FakeDiscovery) {
			discovery.PrependReactor("get", "version", func(clienttesting.Action) (bool, runtime.Object, error) {
				return true, nil, cause
			})
		})
		_, err := client.KubernetesVersion(test.Context())
		if err == nil || !strings.Contains(err.Error(), "Kubernetes のバージョンの取得") || !errors.Is(err, cause) {
			test.Errorf("何をしていたかが付き、元のエラーが残るはずが %v でした", err)
		}
	})
}
