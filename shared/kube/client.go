// Package kube は Kubernetes への接続を担当する。
// 各サービスの cluster パッケージはこの Client を埋め込んで、サービスごとの操作を足す。
package kube

import (
	"context"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	appsclient "k8s.io/client-go/kubernetes/typed/apps/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/tools/clientcmd"
)

// Client は Kubernetes クライアント。どの namespace を対象にするかは、操作のたびに指定する。
type Client struct {
	clientset kubernetes.Interface // Kubernetes API クライアント
	host      string               // 接続先の API サーバー
}

// NewClient は Client を作成する(この時点ではまだクラスタと通信しない)。
// KUBECONFIG や ~/.kube/config があればそれを使い、
// 無ければクラスタ内(Pod の ServiceAccount)の設定を使う。
// kubeContext が空の場合は kubeconfig の current-context を使う。
func NewClient(kubeContext string) (*Client, error) {
	// kubectl と同じ規則で設定(接続先と認証情報)を読み込む
	restConfig, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{CurrentContext: kubeContext},
	).ClientConfig()
	if err != nil {
		return nil, err
	}
	// 読み込んだ設定から API クライアントを作る
	clientset, err := kubernetes.NewForConfig(restConfig)
	if err != nil {
		return nil, err
	}
	return &Client{clientset: clientset, host: restConfig.Host}, nil
}

// NewClientFromClientset は作成済みの API クライアントから Client を作る。
// テストで偽のクラスタ(k8s.io/client-go/kubernetes/fake)を渡すために使う。
func NewClientFromClientset(clientset kubernetes.Interface, host string) *Client {
	return &Client{clientset: clientset, host: host}
}

// Host は接続先の API サーバーを返す。
func (client *Client) Host() string {
	return client.host
}

// Deployments は指定した namespace の Deployment を操作する窓口を返す。
func (client *Client) Deployments(namespace string) appsclient.DeploymentInterface {
	return client.clientset.AppsV1().Deployments(namespace)
}

// Pods は指定した namespace の Pod を操作する窓口を返す。
func (client *Client) Pods(namespace string) coreclient.PodInterface {
	return client.clientset.CoreV1().Pods(namespace)
}

// NewInformerFactory は、全 namespace のリソースをキャッシュする informer の作成元を返す。
// labelSelector に一致するものだけを受け取るので、関係のないリソースでメモリを使わない。
// informer は変更の通知を受け取ってキャッシュを更新するので、読むたびに API を呼ばなくてよい。
func (client *Client) NewInformerFactory(labelSelector string) informers.SharedInformerFactory {
	return informers.NewSharedInformerFactoryWithOptions(
		client.clientset,
		// 定期的な全件の再通知は使わない(キャッシュは通知だけで最新に保たれる)
		time.Duration(0),
		informers.WithTweakListOptions(func(options *metav1.ListOptions) {
			options.LabelSelector = labelSelector
		}),
	)
}

// CheckAccess は認証が通り、指定した namespace の Deployment を参照できるかを確認する。
// バージョン取得などは認証なしで成功することがあるので、権限が必要な一覧取得で確かめる。
func (client *Client) CheckAccess(ctx context.Context, namespace string) error {
	// 中身は使わないので 1 件だけ取得する
	_, err := client.Deployments(namespace).List(ctx, metav1.ListOptions{Limit: 1})
	return err
}
