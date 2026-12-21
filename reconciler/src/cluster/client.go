// Package cluster は reconciler が使う Kubernetes の操作を持つ。
// reconciler は DB の「あるべき状態」をクラスタに反映する、書き込みの権限を持つサービス(dev-docs/rbac.md)。
package cluster

import (
	"go.opentelemetry.io/otel/trace"

	"github.com/launchs-org/shared/kube"
)

// Client は reconciler の Kubernetes クライアント。
// namespace や Deployment などを作る操作は、段階 1 以降でここに足す。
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
