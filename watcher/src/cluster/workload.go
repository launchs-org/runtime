package cluster

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

// ErrNotOwned は、同じ名前のものがあるが、この Workload のものではないことを表す。
var ErrNotOwned = errors.New("この Workload のものではありません")

// activePodsSelector は、終わった Pod(失敗、成功)を、API サーバーの側で除く条件。
// 終わった Pod が溜まっても、読む量が増えないようにする。手元でも、同じ条件で数えない(下の ObserveWorkload)。
const activePodsSelector = "status.phase!=Failed,status.phase!=Succeeded"

// ObserveWorkload は、Workload の Deployment と Pod を読んで、様子を返す(読むだけ)。
// ConfigMap、Secret、Service は読まない。消え終わったかは、持ち主の Deployment で分かる(dev-docs/rbac.md)。
func (client *Client) ObserveWorkload(ctx context.Context, workload model.Workload) (model.WorkloadObservation, error) {
	var observation model.WorkloadObservation
	deployment, err := client.Clientset().AppsV1().Deployments(workload.Namespace()).Get(ctx, workload.Name, metav1.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return observation, fmt.Errorf("Deployment の取得: %w", err)
	}
	// 同じ名前でも、この Workload のものでなければ、状態にも削除の完了にも使わず、失敗にする。
	// 無いものとして扱うと、他のものが居座っているのに、行を消して「消え終わった」ことにしてしまう
	// (reconciler も、そのものには触らないので、人が対応するまで失敗のまま残す)
	if err == nil && !workload.ID.OwnedBy(deployment.Labels) {
		return observation, fmt.Errorf("Deployment %s: %w", workload.Name, ErrNotOwned)
	}
	if err == nil {
		observation = deploymentObservation(deployment)
	}
	// Pod は Deployment の後に読む。Deployment の status が示す数より、Pod が古いことが無いようにするため
	selector := sharedmodel.LabelWorkloadID + "=" + workload.ID.String()
	pods, err := client.Clientset().CoreV1().Pods(workload.Namespace()).List(ctx, metav1.ListOptions{LabelSelector: selector, FieldSelector: activePodsSelector})
	if err != nil {
		return observation, fmt.Errorf("Pod の一覧の取得: %w", err)
	}
	for index := range pods.Items {
		pod := &pods.Items[index]
		// 終わった Pod(失敗、成功)は動いていないので数えない。数えると、残った Pod のせいで stopped にも、行の削除にも進めない。
		// 持ち主の印の無い Pod も数えない
		if !workload.ID.OwnedBy(pod.Labels) || pod.Status.Phase == corev1.PodFailed || pod.Status.Phase == corev1.PodSucceeded {
			continue
		}
		observation.InstanceCount++
		if podReady(pod) {
			observation.ReadyInstanceCount++
		}
	}
	return observation, nil
}

// deploymentObservation は、Deployment から、様子の数を取り出す。
func deploymentObservation(deployment *appsv1.Deployment) model.WorkloadObservation {
	observation := model.WorkloadObservation{
		DeploymentFound: true, Generation: deployment.Generation, ObservedGeneration: deployment.Status.ObservedGeneration,
		SpecReplicas: 1, // Kubernetes の既定値
		Replicas:     int(deployment.Status.Replicas), UpdatedReplicas: int(deployment.Status.UpdatedReplicas),
		AvailableReplicas: int(deployment.Status.AvailableReplicas),
	}
	if deployment.Spec.Replicas != nil {
		observation.SpecReplicas = int(*deployment.Spec.Replicas)
	}
	// 読めなければ 0(どの版でもない)になり、running と判断されない
	observation.TemplateSpecVersion, _ = strconv.Atoi(deployment.Spec.Template.Labels[sharedmodel.LabelSpecVersion])
	return observation
}

// podReady は、Pod が通信を受けられる状態で、消えている途中でないかを返す。
func podReady(pod *corev1.Pod) bool {
	if pod.DeletionTimestamp != nil {
		return false
	}
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodReady {
			return condition.Status == corev1.ConditionTrue
		}
	}
	return false
}
