package cluster

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/launchs-org/shared/model"
)

// failureReasons は「待っていても直らない」とみなすコンテナの待機理由。
// ContainerCreating などの起動途中の理由は含めない(starting として扱う)。
var failureReasons = map[string]bool{
	"ErrImagePull":               true, // イメージを取得できない
	"ImagePullBackOff":           true, // イメージの取得に失敗して再試行を待っている
	"InvalidImageName":           true, // イメージ名の形式が不正
	"CrashLoopBackOff":           true, // 起動してはすぐ終了するのを繰り返している
	"CreateContainerConfigError": true, // 参照している設定が無いなど
	"CreateContainerError":       true, // コンテナを作れない
	"RunContainerError":          true, // コンテナを起動できない
}

// Observe はデプロイに対応する Deployment と Pod を見て、判定に使う情報を返す。
// 状態の判定(running など)はせず、model.Deployment.ObservePods に任せる。
// Pod はキャッシュだけを見る。Deployment がキャッシュに無いときだけ API を呼ぶ(findDeployment を参照)。
func (client *Client) Observe(ctx context.Context, deployment model.Deployment) (model.PodObservation, error) {
	current, err := client.findDeployment(ctx, deployment)
	if err != nil {
		return model.PodObservation{}, err
	}
	if current == nil {
		return model.PodObservation{}, nil
	}

	// runner は Pod にも ID のラベルを付けているので、それで絞り込む
	selector := labels.SelectorFromSet(labels.Set{model.LabelDeploymentID: deployment.ID.String()})
	pods, err := client.pods.Pods(deployment.Namespace).List(selector)
	if err != nil {
		return model.PodObservation{}, err
	}

	observation := model.PodObservation{
		Found: true,
		// 準備できた数は Deployment が数えたものを使う(readinessProbe も考慮されている)
		Ready: current.Status.ReadyReplicas,
	}
	for _, pod := range pods {
		// 終了中の Pod も数える。0 にした後に Pod が残っている間は stopping と判定するため
		observation.Total++
		// 終了中の Pod は消えていくだけなので、失敗の理由は探さない
		if pod.DeletionTimestamp != nil {
			continue
		}
		if reason := podFailureReason(pod); reason != "" && observation.FailureReason == "" {
			observation.FailureReason = reason
		}
	}
	return observation, nil
}

// podFailureReason は Pod が起動に失敗していれば理由を返す。失敗していなければ空を返す。
// キャッシュの中身を指しているので、書き換えないこと。
func podFailureReason(pod *corev1.Pod) string {
	// どのノードにも置けない(リソース不足など)
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodScheduled && condition.Status == corev1.ConditionFalse &&
			condition.Reason == corev1.PodReasonUnschedulable {
			return condition.Reason
		}
	}
	// コンテナが直らない理由で待機している
	for _, container := range pod.Status.ContainerStatuses {
		if waiting := container.State.Waiting; waiting != nil && failureReasons[waiting.Reason] {
			return waiting.Reason
		}
	}
	return ""
}
