package cluster

// テストで使う偽のクラスタとキャッシュをまとめたファイル。テスト本体は操作ごとのファイルにある。

import (
	"testing"

	"github.com/google/uuid"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	appslisters "k8s.io/client-go/listers/apps/v1"
	corelisters "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"

	"github.com/launchs-org/shared/kube"
	"github.com/launchs-org/shared/model"
)

// testNamespace はテストで使う namespace。
const testNamespace = "claude-test"

// testDeployment は DB の行に相当するデプロイを作る。
func testDeployment(replicas int32) model.Deployment {
	return model.Deployment{ID: uuid.New(), Name: "web", Namespace: testNamespace, Replicas: replicas, Status: model.StatusCreated}
}

// kubeDeployment はデプロイに対応する Kubernetes の Deployment を作る。
func kubeDeployment(deployment model.Deployment, id string, ready int32) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      deployment.Name,
			Namespace: deployment.Namespace,
			Labels:    map[string]string{model.LabelDeploymentID: id},
		},
		Status: appsv1.DeploymentStatus{ReadyReplicas: ready},
	}
}

// kubePod はデプロイに属する Pod を作る。status で状態を指定する。
func kubePod(deployment model.Deployment, name string, status corev1.PodStatus) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: deployment.Namespace,
			Labels:    map[string]string{model.LabelDeploymentID: deployment.ID.String()},
		},
		Status: status,
	}
}

// waitingPod はコンテナが reason で待機している Pod の状態を返す。
func waitingPod(reason string) corev1.PodStatus {
	return corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{
		{Name: "app", State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason}}},
	}}
}

// testClient はキャッシュの中身と API の中身を別々に指定して Client を作る。
// 両方を別にすることで、「キャッシュの反映が遅れていて、API にだけある」状態を再現できる。
// 返す fake.Clientset で、API が呼ばれたかを確認できる。
func testClient(test *testing.T, cached []runtime.Object, inAPI []runtime.Object) (*Client, *fake.Clientset) {
	test.Helper()
	deploymentIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
	podIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc})
	for _, object := range cached {
		indexer := deploymentIndexer
		if _, isPod := object.(*corev1.Pod); isPod {
			indexer = podIndexer
		}
		if err := indexer.Add(object); err != nil {
			test.Fatal(err)
		}
	}

	clientset := fake.NewClientset(inAPI...)
	client := &Client{
		Client:      kube.NewClientFromClientset(clientset, "fake"),
		deployments: appslisters.NewDeploymentLister(deploymentIndexer),
		pods:        corelisters.NewPodLister(podIndexer),
	}
	return client, clientset
}

// apiCalls は API が呼ばれた回数を返す。
func apiCalls(clientset *fake.Clientset) int {
	return len(clientset.Actions())
}

// everything はすべてに一致するラベルの条件を返す。
func everything() labels.Selector {
	return labels.Everything()
}
