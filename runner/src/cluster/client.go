// Package cluster は Kubernetes の操作を担当する。
// 業務上の判断はせず、service から指示されたことをクラスタに反映する。
package cluster

import (
	"context"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

// Client は 1 つの namespace を操作する Kubernetes クライアント。
type Client struct {
	clientset kubernetes.Interface // Kubernetes API クライアント
	namespace string               // 操作対象の namespace
	host      string               // 接続先の API サーバー
}

// NewClient は Client を作成する(この時点ではまだクラスタと通信しない)。
// KUBECONFIG や ~/.kube/config があればそれを使い、
// 無ければクラスタ内(Pod の ServiceAccount)の設定を使う。
// kubeContext が空の場合は kubeconfig の current-context を使う。
func NewClient(kubeContext, namespace string) (*Client, error) {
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
	return &Client{clientset: clientset, namespace: namespace, host: restConfig.Host}, nil
}

// Host は接続先の API サーバーを返す。
func (client *Client) Host() string {
	return client.host
}

// CheckAccess は認証が通り、対象の namespace の Deployment を参照できるかを確認する。
// バージョン取得などは認証なしで成功することがあるので、権限が必要な一覧取得で確かめる。
func (client *Client) CheckAccess(ctx context.Context) error {
	// 中身は使わないので 1 件だけ取得する
	_, err := client.clientset.AppsV1().Deployments(client.namespace).List(ctx, metav1.ListOptions{Limit: 1})
	return err
}
