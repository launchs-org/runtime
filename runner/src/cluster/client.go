// Package cluster は runner が使う Kubernetes の操作を持つ。
// runner の Kubernetes の権限は読むだけ(dev-docs/rbac.md)。
package cluster

import (
	"context"

	"go.opentelemetry.io/otel/trace"

	"github.com/launchs-org/shared/kube"
)

// Client は runner の Kubernetes クライアント。
// 機能ごとの操作(Instance の一覧など)は、その機能の cluster に置き、ここには接続と、つながるかの確認だけを置く。
type Client struct {
	*kube.Client
}

// NewClient は Client を作る(この時点ではまだクラスタと通信しない)。
func NewClient(kubeContext string, tracerProvider trace.TracerProvider) (*Client, error) {
	client, err := kube.NewClient(kubeContext, tracerProvider)
	if err != nil {
		return nil, err
	}
	return &Client{Client: client}, nil
}

// Ping は Kubernetes に接続できるか(認証と権限が正しいか)を確かめる(GET /healthz)。
// runner に許した数少ない操作の1つ(kube-system の namespace の取得)で確かめる。
func (client *Client) Ping(ctx context.Context) error {
	_, err := client.ClusterUID(ctx)
	return err
}
