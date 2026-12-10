package cluster

import (
	"context"

	"github.com/launchs-org/shared/model"
)

// Exists はデプロイに対応する Deployment が、まだクラスタに残っているかを返す。
// runner は Pod が消え終わるまで Deployment が残る方式(Foreground)で削除するので、
// Deployment が無ければ Pod も無い。
// 「無い」と答える前には必ず API で確かめる(findDeployment を参照)。
// 確認できなかった場合はエラーを返す(「無い」とはみなさない)。
func (client *Client) Exists(ctx context.Context, deployment model.Deployment) (bool, error) {
	current, err := client.findDeployment(ctx, deployment)
	if err != nil {
		return false, err
	}
	return current != nil, nil
}
