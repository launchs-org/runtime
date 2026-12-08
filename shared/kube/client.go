// Package kube は Kubernetes への接続を担当する。
// 各サービスの cluster パッケージはこの Client を埋め込んで、サービスごとの操作を足す。
package kube

import (
	"context"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	appsclient "k8s.io/client-go/kubernetes/typed/apps/v1"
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

// Host は接続先の API サーバーを返す。
func (client *Client) Host() string {
	return client.host
}

// Deployments は指定した namespace の Deployment を操作する窓口を返す。
func (client *Client) Deployments(namespace string) appsclient.DeploymentInterface {
	return client.clientset.AppsV1().Deployments(namespace)
}

// CheckAccess は認証が通り、指定した namespace の Deployment を参照できるかを確認する。
// バージョン取得などは認証なしで成功することがあるので、権限が必要な一覧取得で確かめる。
func (client *Client) CheckAccess(ctx context.Context, namespace string) error {
	// 中身は使わないので 1 件だけ取得する
	_, err := client.Deployments(namespace).List(ctx, metav1.ListOptions{Limit: 1})
	return err
}
