// Package pod は、Workload の Pod の読み方のうち、2つ以上の機能(Workload、履歴、Workload の鍵)が同じにするものを持つ。
// 読むだけで、書き込みはしない(dev-docs/rbac.md)。
package pod

import (
	"context"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/shared/kube"
	sharedmodel "github.com/launchs-org/shared/model"
)

// ActiveSelector は、終わった Pod(失敗、成功)を、API サーバーの側で除く条件。
// 終わった Pod が溜まっても、読む量が増えないようにする。手元でも、同じ条件で確かめること。
const ActiveSelector = "status.phase!=Failed,status.phase!=Succeeded"

// List は、Workload の Pod を読む。options には、読む量を減らす条件(FieldSelector と Limit)だけを入れる。
// どの Workload のものかの条件(LabelSelector)は、付け忘れると他の Workload の Pod まで読むので、ここで入れる。
func List(ctx context.Context, client *kube.Client, tenantID sharedmodel.TenantID, id sharedmodel.WorkloadID, options metav1.ListOptions) ([]corev1.Pod, error) {
	options.LabelSelector = sharedmodel.LabelWorkloadID + "=" + id.String()
	pods, err := client.Clientset().CoreV1().Pods(tenantID.Namespace()).List(ctx, options)
	if err != nil {
		return nil, fmt.Errorf("Pod の一覧の取得: %w", err)
	}
	return pods.Items, nil
}

// LastTransition は、Pod の条件が最後に変わった時刻を返す。追い出された時刻の代わりに使う。無ければ作られた時刻。
func LastTransition(pod *corev1.Pod) time.Time {
	latest := pod.CreationTimestamp.Time
	for _, condition := range pod.Status.Conditions {
		if condition.LastTransitionTime.After(latest) {
			latest = condition.LastTransitionTime.Time
		}
	}
	return latest
}

// KilledMeansOOM は、終了コード 137(強制終了)で理由が Error のコンテナを、メモリ不足とみなしてよいかを返す。
// ランタイムによっては(検証用の環境、gVisor)、メモリ不足の kill を OOMKilled と報告しないため。
// liveness が付いていると、確認の失敗で止められたのと区別できず、消えている途中の Pod は、消すために止められたので、みなさない。
// ノードから追い出された Pod や、ノードの停止で終わった Pod(Failed か、Pod の reason がある)も、kubelet が強制終了すると 137 に
// なるので、みなさない。みなすと、待っても直らない理由になり、作り直せば直るのに、反映の途中ですぐ失敗にしてしまうため。
func KilledMeansOOM(pod *corev1.Pod, containerName string) bool {
	if pod.DeletionTimestamp != nil || pod.Status.Reason != "" {
		return false
	}
	// job の Pod(作り直さない)は、コンテナが終われば必ず Failed になるので、Failed では除かない
	if pod.Status.Phase == corev1.PodFailed && pod.Spec.RestartPolicy != corev1.RestartPolicyNever {
		return false
	}
	for index := range pod.Spec.Containers {
		if pod.Spec.Containers[index].Name == containerName && pod.Spec.Containers[index].LivenessProbe != nil {
			return false
		}
	}
	return true
}
