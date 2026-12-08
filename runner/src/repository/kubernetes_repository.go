// Package repository は外部(Kubernetes など)へのアクセスを担当する。
// 業務上の判断はせず、読み書きだけを行う。
package repository

import (
	"context"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

// NewKubernetesClient は Kubernetes クライアントと接続先ホストを返す。
// KUBECONFIG や ~/.kube/config があればそれを使い、
// 無ければクラスタ内(Pod の ServiceAccount)の設定を使う。
// kubeContext が空の場合は kubeconfig の current-context を使う。
func NewKubernetesClient(kubeContext string) (kubernetes.Interface, string, error) {
	// kubectl と同じ規則で設定(接続先と認証情報)を読み込む
	restConfig, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{CurrentContext: kubeContext},
	).ClientConfig()
	if err != nil {
		return nil, "", err
	}
	// 読み込んだ設定から API クライアントを作る
	clientset, err := kubernetes.NewForConfig(restConfig)
	if err != nil {
		return nil, "", err
	}
	return clientset, restConfig.Host, nil
}

// KubernetesRepository は Kubernetes のリソースを操作する。
type KubernetesRepository struct {
	client    kubernetes.Interface // Kubernetes API クライアント
	namespace string               // 操作対象の namespace
}

// NewKubernetesRepository は KubernetesRepository を作成する。
func NewKubernetesRepository(client kubernetes.Interface, namespace string) *KubernetesRepository {
	return &KubernetesRepository{client: client, namespace: namespace}
}

// CheckAccess は認証が通り、対象の namespace の Deployment を参照できるかを確認する。
// バージョン取得などは認証なしで成功することがあるので、権限が必要な一覧取得で確かめる。
func (repo *KubernetesRepository) CheckAccess(ctx context.Context) error {
	// 中身は使わないので 1 件だけ取得する
	_, err := repo.client.AppsV1().Deployments(repo.namespace).List(ctx, metav1.ListOptions{Limit: 1})
	return err
}
