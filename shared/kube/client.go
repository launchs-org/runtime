// Package kube は Kubernetes への接続を担当する。
// 各サービスの cluster パッケージはこの Client を埋め込んで、サービスごとの操作を足す。
package kube

import (
	"context"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

// clusterIDNamespace はクラスタを識別する ID を取り出す namespace。
// kube-system はどのクラスタにも必ずあり、クラスタを作り直さない限り UID が変わらないので、
// DB とクラスタの組み合わせが正しいかの目印に使う。
const clusterIDNamespace = "kube-system"

// Client は Kubernetes クライアント。どの namespace を対象にするかは、操作のたびに指定する。
type Client struct {
	clientset kubernetes.Interface // Kubernetes API クライアント
	host      string               // 接続先の API サーバー(ログに出して、どのクラスタを見ているかを確かめるため)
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

// NewClientFromClientset は作成済みの clientset から Client を作る。
// テストで client-go の偽物(fake.NewSimpleClientset)を渡すために使う。
func NewClientFromClientset(clientset kubernetes.Interface, host string) *Client {
	return &Client{clientset: clientset, host: host}
}

// Host は接続先の API サーバーを返す。
func (client *Client) Host() string {
	return client.host
}

// Clientset は Kubernetes API クライアントを返す。
// 各サービスの cluster パッケージが、種類ごとの操作を組み立てるのに使う。
func (client *Client) Clientset() kubernetes.Interface {
	return client.clientset
}

// ClusterUID はクラスタを識別する ID(kube-system の namespace の UID)を返す。
// 認証や権限が正しくなければここで失敗するので、起動時の接続確認も兼ねる。
func (client *Client) ClusterUID(ctx context.Context) (string, error) {
	namespace, err := client.clientset.CoreV1().Namespaces().Get(ctx, clusterIDNamespace, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("namespace %s の取得: %w", clusterIDNamespace, err)
	}
	return string(namespace.UID), nil
}
