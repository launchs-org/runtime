package cluster

import (
	"context"
	"strconv"

	corev1 "k8s.io/api/core/v1"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

// VersionRunning は、鍵の版の Pod が残っているかを返す(読むだけ)。
// 消えている途中の Pod も、まだ動いていて鍵を使うことがあるので、残っているとみなす。終わった Pod(失敗、成功)は数えない。
func (client *Client) VersionRunning(ctx context.Context, key model.StaleKey) (bool, error) {
	pods, err := client.listPods(ctx, model.Workload{ID: key.WorkloadID, TenantID: key.TenantID}, activePodsSelector, 0)
	if err != nil {
		return false, err
	}
	for index := range pods {
		pod := &pods[index]
		if pod.Status.Phase == corev1.PodFailed || pod.Status.Phase == corev1.PodSucceeded {
			continue
		}
		if pod.Labels[sharedmodel.LabelSpecVersion] == strconv.Itoa(key.SpecVersion) {
			return true, nil
		}
	}
	return false, nil
}
