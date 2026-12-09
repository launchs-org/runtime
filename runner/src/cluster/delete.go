package cluster

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/shared/model"
)

// DeleteDeployment は Deployment の削除を指示する。削除し終わるのは待たない。
// 対応する Deployment が既に無い場合は、削除済みとして成功を返す。
func (client *Client) DeleteDeployment(ctx context.Context, deployment *model.Deployment) error {
	deployments := client.deployments()

	current, err := deployments.Get(ctx, deployment.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// 同じ名前でも ID が違えば別物なので、削除しない
	if current.Labels[model.LabelDeploymentID] != deployment.ID.String() {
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
