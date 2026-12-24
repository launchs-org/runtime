// Package cluster は、reconciler の Kubernetes への接続を作る。操作は、機能ごとの cluster(workload/cluster など)に置く。
// reconciler は DB の「あるべき状態」をクラスタに反映する、書き込みの権限を持つサービス(dev-docs/rbac.md)。
package cluster

import (
	"go.opentelemetry.io/otel/trace"

	"github.com/launchs-org/shared/kube"
)

// Client は reconciler の Kubernetes クライアント。ここは接続だけで、操作は、機能ごとの cluster に置く。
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
