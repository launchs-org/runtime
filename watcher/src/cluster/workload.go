package cluster

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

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

// failedPodsSelector は、追い出された Pod などの、失敗で終わった Pod だけを読む条件。
const failedPodsSelector = "status.phase==Failed"

// maxFailedPods は、足りていない間に別に読む、失敗で終わった Pod の上限。
// これより多く残っていると見つからないことがあり、そのときは instances_unavailable か deploy_timeout だけになる。
const maxFailedPods = 50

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
	pods, err := client.listPods(ctx, workload, activePodsSelector, 0)
	if err != nil {
		return observation, err
	}
	for index := range pods {
		pod := &pods[index]
		// 終わった Pod(失敗、成功)は動いていないので数えない。数えると、残った Pod のせいで stopped にも、行の削除にも進めない。
		// 持ち主の印の無い Pod も数えない
		if !workload.ID.OwnedBy(pod.Labels) || pod.Status.Phase == corev1.PodFailed || pod.Status.Phase == corev1.PodSucceeded {
			continue
		}
		observation.InstanceCount++
		if podReady(pod) {
			observation.ReadyInstanceCount++
		}
		observation.Pods = append(observation.Pods, podObservation(pod))
	}
	return observation, nil
}

// ObserveFailedPods は、失敗で終わった Pod(追い出されたものなど)を、理由が分かる形で返す(読むだけ)。
// 普段の一覧から除いているので、足りていない間だけ呼ぶ。50 件までしか読まない。
func (client *Client) ObserveFailedPods(ctx context.Context, workload model.Workload) ([]model.PodObservation, error) {
	pods, err := client.listPods(ctx, workload, failedPodsSelector, maxFailedPods)
	if err != nil {
		return nil, err
	}
	var observed []model.PodObservation
	for index := range pods {
		pod := &pods[index]
		if !workload.ID.OwnedBy(pod.Labels) || pod.Status.Phase != corev1.PodFailed {
			continue
		}
		observed = append(observed, podObservation(pod))
	}
	return observed, nil
}

// listPods は、Workload の Pod を、条件(FieldSelector)つきで読む。limit が 0 なら件数を区切らない。
func (client *Client) listPods(ctx context.Context, workload model.Workload, fieldSelector string, limit int64) ([]corev1.Pod, error) {
	selector := sharedmodel.LabelWorkloadID + "=" + workload.ID.String()
	pods, err := client.Clientset().CoreV1().Pods(workload.Namespace()).List(ctx, metav1.ListOptions{LabelSelector: selector, FieldSelector: fieldSelector, Limit: limit})
	if err != nil {
		return nil, fmt.Errorf("Pod の一覧の取得: %w", err)
	}
	return pods.Items, nil
}

// deploymentObservation は、Deployment から、様子の数を取り出す。
func deploymentObservation(deployment *appsv1.Deployment) model.WorkloadObservation {
	observation := model.WorkloadObservation{
		DeploymentFound: true, Generation: deployment.Generation, ObservedGeneration: deployment.Status.ObservedGeneration,
		SpecReplicas: 1, // Kubernetes の既定値
		Replicas:     int(deployment.Status.Replicas), UpdatedReplicas: int(deployment.Status.UpdatedReplicas),
		AvailableReplicas: int(deployment.Status.AvailableReplicas), DeploymentProblem: deploymentProblem(deployment),
	}
	if deployment.Spec.Replicas != nil {
		observation.SpecReplicas = int(*deployment.Spec.Replicas)
	}
	// 読めなければ 0(どの版でもない)になり、running と判断されない
	observation.TemplateSpecVersion, _ = strconv.Atoi(deployment.Spec.Template.Labels[sharedmodel.LabelSpecVersion])
	observation.TemplateRestartGeneration = restartGeneration(deployment.Spec.Template.Annotations)
	return observation
}

// restartGeneration は、注釈の再起動の回数を返す。無いか読めなければ -1(今の回数と一致しない)。
func restartGeneration(annotations map[string]string) int {
	value, err := strconv.Atoi(annotations[sharedmodel.AnnotationRestartGeneration])
	if err != nil {
		return -1
	}
	return value
}

// deploymentProblem は、Deployment の条件から、理由の code を決める。
// ReplicaFailure の FailedCreate だけを見る(FailedDelete は見ない)。上限超過は、Kubernetes が理由の種類を分けて返さないので、
// 文に exceeded quota があるかで見分ける(文は、見分けるのに使うだけで、DB にも応答にも出さない)。
func deploymentProblem(deployment *appsv1.Deployment) string {
	for _, condition := range deployment.Status.Conditions {
		if condition.Type != appsv1.DeploymentReplicaFailure || condition.Status != corev1.ConditionTrue || condition.Reason != "FailedCreate" {
			continue
		}
		if strings.Contains(condition.Message, "exceeded quota") {
			return sharedmodel.ReasonQuotaExceeded
		}
		return sharedmodel.ReasonCreateFailed
	}
	return ""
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
