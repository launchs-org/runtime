package cluster

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/shared/model"
)

// CreateDeployment は指定イメージを指定レプリカ数で起動する Deployment を作成する。
// 同じ名前の Deployment がある場合は model.ErrAlreadyExists を返す。
func (client *Client) CreateDeployment(ctx context.Context, deployment *model.Deployment) error {
	// クラスタに作成を依頼する(Pod の起動完了は待たない)
	_, err := client.deployments().
		Create(ctx, client.deploymentManifest(deployment), metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return model.ErrAlreadyExists
	}
	return err
}
