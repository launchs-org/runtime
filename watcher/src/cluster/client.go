// Package cluster は watcher が使う Kubernetes の操作を持つ。
// watcher の Kubernetes の権限は読むだけ(dev-docs/rbac.md)。
package cluster

import (
	"go.opentelemetry.io/otel/trace"

	"github.com/launchs-org/shared/kube"
)

// Client は watcher の Kubernetes クライアント。
// ここは接続だけで、読む操作は、機能ごとの cluster に置く。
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
