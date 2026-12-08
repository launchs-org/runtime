package cluster

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"

	"github.com/launchs-org/shared/model"
)

// UpdateDeployment は deployment の内容から manifest を作り直して、クラスタの Deployment を置き換える。
// DB の内容が正なので、クラスタ側で手で変更した項目は元に戻る。
// Pod のひな形が変わらなければ、動いている Pod は作り直されない。
// 対応する Deployment が無い場合は model.ErrNotInCluster を返す。
func (client *Client) UpdateDeployment(ctx context.Context, deployment *model.Deployment) error {
	deployments := client.deployments()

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
		if current.Labels[model.LabelDeploymentID] != deployment.ID.String() {
			return model.ErrNotInCluster
		}

		manifest := client.deploymentManifest(deployment)
		// 確認した版を指定して、その後に変わっていた場合は競合エラーになるようにする
		manifest.ResourceVersion = current.ResourceVersion
		_, err = deployments.Update(ctx, manifest, metav1.UpdateOptions{})
		return err
	})
}
