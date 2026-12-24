// Package cluster は、Tenant のための Kubernetes の操作を持つ。
package cluster

import "github.com/launchs-org/shared/kube"

// Client は、Tenant のための Kubernetes クライアント。
type Client struct {
	*kube.Client
	maxPods int // Tenant の Pod の数の上限(ResourceQuota の pods)。Tenant の quota とは別に、実行基盤が決める
}

// NewClient は、つなぎ済みのクライアントを使う Client を作る。
func NewClient(client *kube.Client, maxPods int) *Client {
	return &Client{Client: client, maxPods: maxPods}
}
