// Package cluster は reconciler が使う Kubernetes の操作を持つ。
// reconciler は DB の「あるべき状態」をクラスタに反映する、書き込みの権限を持つサービス(dev-docs/rbac.md)。
package cluster

import (
	"go.opentelemetry.io/otel/trace"

	"github.com/launchs-org/shared/kube"
)

// Client は reconciler の Kubernetes クライアント。
type Client struct {
	*kube.Client
	runtimeClass string // 利用者のコンテナを隔離するための RuntimeClass の名前。空なら付けない
	maxPods      int    // Tenant の Pod の数の上限(ResourceQuota の pods)。Tenant の quota とは別に、実行基盤が決める
}

// NewClient は Client を作る(この時点ではまだクラスタと通信しない)。
func NewClient(kubeContext, runtimeClass string, maxPods int, tracerProvider trace.TracerProvider) (*Client, error) {
	client, err := kube.NewClient(kubeContext, tracerProvider)
	if err != nil {
		return nil, err
	}
	return &Client{Client: client, runtimeClass: runtimeClass, maxPods: maxPods}, nil
}
