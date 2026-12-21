// Package cluster は migrate が使う Kubernetes の操作を持つ。
package cluster

import (
	"go.opentelemetry.io/otel/trace"

	"github.com/launchs-org/shared/kube"
)

// Client は migrate の Kubernetes クライアント。
// 今はクラスタの ID の取得(kube.Client の ClusterUID)だけを使う。
// 作り方の移行(manifest の置き換え)は、段階 9 でここに足す。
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
