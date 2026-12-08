package cluster

// Deployment の操作に共通する定義。操作は create.go / scale.go / delete.go にある。

import (
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/shared/model"
)

// Deployment と Pod に付けるラベルのキー(ID のラベルは model.LabelDeploymentID)。
const (
	labelName      = "app.kubernetes.io/name"       // Deployment 名
	labelManagedBy = "app.kubernetes.io/managed-by" // 管理しているシステム
)

// deploymentManifest は作成や置き換えに使う Deployment の定義(YAML の manifest に相当する)を組み立てる。
func (client *Client) deploymentManifest(deployment *model.Deployment) *appsv1.Deployment {
	// Deployment と Pod を紐づけるためのラベル
	labels := map[string]string{
		model.LabelDeploymentID: deployment.ID.String(),
		labelName:               deployment.Name,
		labelManagedBy:          "runner", // runner が作ったものだと分かるようにする
	}

	// API にはポインタで渡す必要があるので、変数に入れておく
	automountToken := false

	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: deployment.Name, Namespace: client.namespace, Labels: labels},
		Spec: appsv1.DeploymentSpec{
			// 起動する Pod の数
			Replicas: &deployment.Replicas,
			// この Deployment が管理する Pod の条件
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			// Pod のひな形
			Template: corev1.PodTemplateSpec{
				// Selector と一致するラベルを付ける
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					// 利用者のコンテナから Kubernetes API を触れないようにする
					AutomountServiceAccountToken: &automountToken,
					Containers: []corev1.Container{
						{Name: "app", Image: deployment.Image},
					},
				},
			},
		},
	}
}
