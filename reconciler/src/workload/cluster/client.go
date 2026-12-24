// Package cluster は、Workload(job、鍵、古い版の片付けを含む) のための Kubernetes の操作を持つ。
package cluster

import "github.com/launchs-org/shared/kube"

// Client は、Workload(job、鍵、古い版の片付けを含む) のための Kubernetes クライアント。
type Client struct {
	*kube.Client
	runtimeClass string // 利用者のコンテナを隔離するための RuntimeClass の名前。空なら付けない
}

// NewClient は、つなぎ済みのクライアントを使う Client を作る。
func NewClient(client *kube.Client, runtimeClass string) *Client {
	return &Client{Client: client, runtimeClass: runtimeClass}
}
