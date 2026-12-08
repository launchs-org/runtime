package cluster

import (
	"context"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"

	"github.com/launchs-org/runner/model"
)

// Deployment と Pod に付けるラベルのキー。
const (
	LabelDeploymentID = "launchs.org/deployment-id"    // DB の deployments.id(突き合わせに使う)
	labelName         = "app.kubernetes.io/name"       // Deployment 名
	labelManagedBy    = "app.kubernetes.io/managed-by" // 管理しているシステム
)

// CreateDeployment は指定イメージを指定レプリカ数で起動する Deployment を作成する。
// 同じ名前の Deployment がある場合は model.ErrAlreadyExists を返す。
func (client *Client) CreateDeployment(ctx context.Context, deployment *model.Deployment) error {
	// クラスタに作成を依頼する(Pod の起動完了は待たない)
	_, err := client.clientset.AppsV1().Deployments(client.namespace).
		Create(ctx, client.deploymentManifest(deployment), metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return model.ErrAlreadyExists
	}
	return err
}

// UpdateDeployment は deployment の内容から manifest を作り直して、クラスタの Deployment を置き換える。
// DB の内容が正なので、クラスタ側で手で変更した項目は元に戻る。
// Pod のひな形が変わらなければ、動いている Pod は作り直されない。
// 対応する Deployment が無い場合は model.ErrNotInCluster を返す。
func (client *Client) UpdateDeployment(ctx context.Context, deployment *model.Deployment) error {
	deployments := client.clientset.AppsV1().Deployments(client.namespace)

	// 読み込んでから書き込むまでの間に Kubernetes が状態を更新すると競合するので、その場合はやり直す
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		current, err := deployments.Get(ctx, deployment.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return model.ErrNotInCluster
		}
		if err != nil {
			return err
		}
		// 同じ名前でも ID が違えば別物なので、勝手に置き換えない
		if current.Labels[LabelDeploymentID] != deployment.ID.String() {
			return model.ErrNotInCluster
		}

		manifest := client.deploymentManifest(deployment)
		// 確認した版を指定して、その後に変わっていた場合は競合エラーになるようにする
		manifest.ResourceVersion = current.ResourceVersion
		_, err = deployments.Update(ctx, manifest, metav1.UpdateOptions{})
		return err
	})
}

// DeleteDeployment は Deployment の削除を指示する。削除し終わるのは待たない。
// 対応する Deployment が既に無い場合は、削除済みとして成功を返す。
func (client *Client) DeleteDeployment(ctx context.Context, deployment *model.Deployment) error {
	deployments := client.clientset.AppsV1().Deployments(client.namespace)

	current, err := deployments.Get(ctx, deployment.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// 同じ名前でも ID が違えば別物なので、削除しない
	if current.Labels[LabelDeploymentID] != deployment.ID.String() {
		return nil
	}

	// Foreground は Pod などが消え終わるまで Deployment を残す方式
	propagation := metav1.DeletePropagationForeground
	err = deployments.Delete(ctx, deployment.Name, metav1.DeleteOptions{
		PropagationPolicy: &propagation,
		// 確認した後に同じ名前で作り直された場合は、削除しないようにする
		Preconditions: &metav1.Preconditions{UID: &current.UID},
	})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

// deploymentManifest は作成や置き換えに使う Deployment の定義(YAML の manifest に相当する)を組み立てる。
func (client *Client) deploymentManifest(deployment *model.Deployment) *appsv1.Deployment {
	// Deployment と Pod を紐づけるためのラベル
	labels := map[string]string{
		LabelDeploymentID: deployment.ID.String(),
		labelName:         deployment.Name,
		labelManagedBy:    "runner", // runner が作ったものだと分かるようにする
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
