// Package cluster は Kubernetes の操作を担当する。
// 業務上の判断はせず、service から指示されたことをクラスタに反映する。
package cluster

import (
	"context"

	appsclient "k8s.io/client-go/kubernetes/typed/apps/v1"

	"github.com/launchs-org/shared/kube"
)

// Client は runner が行う Kubernetes の操作をまとめる。
// 接続まわり(Host など)は、埋め込んだ kube.Client のものを使う。
type Client struct {
	*kube.Client
	namespace string // runner がコンテナを起動する namespace
}

// NewClient は Client を作成する(この時点ではまだクラスタと通信しない)。
func NewClient(kubeContext, namespace string) (*Client, error) {
	kubeClient, err := kube.NewClient(kubeContext)
	if err != nil {
		return nil, err
	}
	return &Client{Client: kubeClient, namespace: namespace}, nil
}

// CheckAccess は runner の namespace の Deployment を参照できるかを確認する。
func (client *Client) CheckAccess(ctx context.Context) error {
	return client.Client.CheckAccess(ctx, client.namespace)
}

// deployments は runner の namespace の Deployment を操作する窓口を返す。
func (client *Client) deployments() appsclient.DeploymentInterface {
	return client.Deployments(client.namespace)
}
