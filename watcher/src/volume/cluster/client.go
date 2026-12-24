// Package cluster は、Volume の機能が使う Kubernetes の操作を持つ。読むだけ(dev-docs/rbac.md)。
package cluster

import "github.com/launchs-org/shared/kube"

// Client は、Volume の様子を読む Kubernetes クライアント。
type Client struct {
	*kube.Client
}

// NewClient は、つなぎ済みのクライアントを使う Client を作る。
func NewClient(client *kube.Client) *Client {
	return &Client{Client: client}
}
