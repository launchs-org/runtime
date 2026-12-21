package cluster

import (
	"context"
	"fmt"
)

// KubernetesVersion は API サーバーの /version を読んで、gitVersion(v1.34.1+k3s1 など)を返す。
// /version は認証済みなら誰でも読めるので、権限を足さなくてよい(dev-docs/rbac.md)。
func (client *Client) KubernetesVersion(ctx context.Context) (string, error) {
	info, err := client.Clientset().Discovery().ServerVersionWithContext(ctx)
	if err != nil {
		return "", fmt.Errorf("Kubernetes のバージョンの取得: %w", err)
	}
	return info.GitVersion, nil
}
