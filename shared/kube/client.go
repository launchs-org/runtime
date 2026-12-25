// Package kube は Kubernetes への接続を担当する。
// 各サービスの cluster パッケージはこの Client を埋め込んで、サービスごとの操作を足す。
package kube

import (
	"context"
	"fmt"
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/trace"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// clusterIDNamespace はクラスタを識別する ID を取り出す namespace。
// kube-system はどのクラスタにも必ずあり、クラスタを作り直さない限り UID が変わらないので、
// DB とクラスタの組み合わせが正しいかの目印に使う。
const clusterIDNamespace = "kube-system"

// Client は Kubernetes クライアント。どの namespace を対象にするかは、操作のたびに指定する。
type Client struct {
	clientset kubernetes.Interface // Kubernetes API クライアント
	cache     *objectCache         // watch で受け取った写し(StartCache を呼ぶまでは空)
	host      string               // 接続先の API サーバー(ログに出して、どのクラスタを見ているかを確かめるため)
	config    *rest.Config         // 接続の設定(ノードに直接つなぐときに、認証情報を使い回す)。テストでは nil
}

// NewClient は Client を作成する(この時点ではまだクラスタと通信しない)。
// KUBECONFIG や ~/.kube/config があればそれを使い、
// 無ければクラスタ内(Pod の ServiceAccount)の設定を使う。
// kubeContext が空の場合は kubeconfig の current-context を使う。
// tracerProvider には、呼び出しを区間として記録する提供者を渡す。
func NewClient(kubeContext string, tracerProvider trace.TracerProvider) (*Client, error) {
	// kubectl と同じ規則で設定(接続先と認証情報)を読み込む
	restConfig, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{CurrentContext: kubeContext},
	).ClientConfig()
	if err != nil {
		return nil, err
	}
	tuneRateLimit(restConfig)
	// Kubernetes への呼び出しを、親の区間の中の区間として記録する。
	// 認証のヘッダーは区間の属性に入らない(URL、メソッド、番号だけを記録する)。
	restConfig.Wrap(func(transport http.RoundTripper) http.RoundTripper {
		return readOnlyTransport{next: otelhttp.NewTransport(transport, otelhttp.WithTracerProvider(tracerProvider))}
	})
	// 読み込んだ設定から API クライアントを作る
	clientset, err := kubernetes.NewForConfig(restConfig)
	if err != nil {
		return nil, err
	}
	client := NewClientFromClientset(clientset, restConfig.Host)
	client.config = restConfig
	return client, nil
}

// tuneRateLimit は、クライアント側の呼び出し回数の制限を上げる。
// client-go の既定(5 QPS、バースト 10)では、Workload が増えると 1 回の確認で読む回数が足りず、
// クライアント側で待たされる。API サーバーを使い切らない範囲で上げる(変化は watch で受け取るが、書く前と、写しに無いものは API を読む)。
func tuneRateLimit(restConfig *rest.Config) {
	restConfig.QPS = 100
	restConfig.Burst = 200
}

// NewClientFromClientset は作成済みの clientset から Client を作る。
// テストで client-go の偽物(fake.NewSimpleClientset)を渡すために使う。
func NewClientFromClientset(clientset kubernetes.Interface, host string) *Client {
	return &Client{clientset: clientset, cache: &objectCache{}, host: host}
}

// Host は接続先の API サーバーを返す。
func (client *Client) Host() string {
	return client.host
}

// Clientset は Kubernetes API クライアントを返す。
// 各サービスの cluster パッケージが、種類ごとの操作を組み立てるのに使う。
func (client *Client) Clientset() kubernetes.Interface {
	return cachedClientset{Interface: client.clientset, store: client.cache}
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
