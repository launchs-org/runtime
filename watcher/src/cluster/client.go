// Package cluster は Kubernetes の参照を担当する。watcher はクラスタを変更しない。
package cluster

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/shared/kube"
	"github.com/launchs-org/shared/model"
)

// Client は watcher が行う Kubernetes の参照をまとめる。
// 接続まわり(Host など)は、埋め込んだ kube.Client のものを使う。
type Client struct {
	*kube.Client
}

// NewClient は Client を作成する(この時点ではまだクラスタと通信しない)。
func NewClient(kubeContext string) (*Client, error) {
	kubeClient, err := kube.NewClient(kubeContext)
	if err != nil {
		return nil, err
	}
	return &Client{Client: kubeClient}, nil
}

// Exists はデプロイに対応する Deployment が、まだクラスタに残っているかを返す。
// runner は Pod が消え終わるまで Deployment が残る方式(Foreground)で削除するので、
// Deployment が無ければ Pod も無い。
// 確認できなかった場合はエラーを返す(「無い」とはみなさない)。
func (client *Client) Exists(ctx context.Context, deployment model.Deployment) (bool, error) {
	// 行に記録されている namespace を確認する
	current, err := client.Deployments(deployment.Namespace).Get(ctx, deployment.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// 同じ名前でも ID が違えば別物なので、対象は残っていない
	return current.Labels[model.LabelDeploymentID] == deployment.ID.String(), nil
}
