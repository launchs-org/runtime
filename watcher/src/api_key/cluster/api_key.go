package cluster

import (
	"context"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	podbase "github.com/launchs-org/watcher/base/pod"

	corev1 "k8s.io/api/core/v1"

	"github.com/launchs-org/watcher/api_key/model"
)

// VersionRunning は、鍵の版の Pod が残っているかを返す(読むだけ)。
// 消えている途中の Pod も、まだ動いていて鍵を使うことがあるので、残っているとみなす。終わった Pod(失敗、成功)は数えない。
func (client *Client) VersionRunning(ctx context.Context, key model.StaleKey) (bool, error) {
	pods, err := podbase.List(ctx, client.Client, key.TenantID, key.WorkloadID, metav1.ListOptions{FieldSelector: podbase.ActiveSelector})
	if err != nil {
		return false, err
	}
	for index := range pods {
		pod := &pods[index]
		if pod.Status.Phase == corev1.PodFailed || pod.Status.Phase == corev1.PodSucceeded {
			continue
		}
		if key.MadeFor(pod.Labels) {
			return true, nil
		}
	}
	return false, nil
}
