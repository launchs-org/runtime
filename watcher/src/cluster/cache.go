package cluster

import (
	"context"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/shared/model"
)

// findDeployment はデプロイに対応する Deployment を探す。無ければ nil を返す。
// まずキャッシュを見て、キャッシュに無いときだけ API で確かめる。
// キャッシュは通知が届くまで少し遅れるので、作成直後の Deployment がまだ入っていないことがある。
// 「無い」と答えると行の削除や missing につながるので、その場合だけ API で確かめ直す。
// 「有る」は遅れていても害が無いので(次の回でまた確認する)、キャッシュの答えをそのまま使う。
func (client *Client) findDeployment(ctx context.Context, deployment model.Deployment) (*appsv1.Deployment, error) {
	cached, err := client.deployments.Deployments(deployment.Namespace).Get(deployment.Name)
	if err == nil && matchesID(cached, deployment) {
		return cached, nil
	}
	if err != nil && !apierrors.IsNotFound(err) {
		return nil, err
	}

	current, err := client.Deployments(deployment.Namespace).Get(ctx, deployment.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !matchesID(current, deployment) {
		return nil, nil
	}
	return current, nil
}

// matchesID は Deployment がデプロイと同じ ID を持つかを返す。
// 同じ名前でも ID が違えば、作り直された別物なので対象ではない。
func matchesID(current *appsv1.Deployment, deployment model.Deployment) bool {
	return current.Labels[model.LabelDeploymentID] == deployment.ID.String()
}
