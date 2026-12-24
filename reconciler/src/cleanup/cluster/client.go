// Package cluster は、DB に行の無いものの片付け のための Kubernetes の操作を持つ。
package cluster

import "github.com/launchs-org/shared/kube"

// Client は、DB に行の無いものの片付け のための Kubernetes クライアント。
type Client struct {
	*kube.Client
}

// NewClient は、つなぎ済みのクライアントを使う Client を作る。
func NewClient(client *kube.Client) *Client {
	return &Client{Client: client}
}
