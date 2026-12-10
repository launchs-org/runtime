package repository

import (
	"context"

	"github.com/launchs-org/shared/model"
)

// FindCreated は全 namespace の、削除中でないデプロイを返す。
func (repo *DeploymentRepository) FindCreated(ctx context.Context) ([]model.Deployment, error) {
	var deployments []model.Deployment
	err := repo.db.WithContext(ctx).
		Where("status = ?", model.StatusCreated).
		Find(&deployments).Error
	return deployments, err
}

// SavePods は Pod の起動状態だけを保存する。
// runner が変更するレプリカ数や状態は上書きしないように、pod_ のカラムだけを更新する。
// 確認している間に削除が始まった行は更新しない。
func (repo *DeploymentRepository) SavePods(ctx context.Context, deployment model.Deployment) error {
	pods := deployment.Pods
	return repo.db.WithContext(ctx).
		Model(&model.Deployment{}).
		Where("id = ? AND status = ?", deployment.ID, model.StatusCreated).
		// map で渡すと、0 や空文字も保存される
		Updates(map[string]any{
			"pod_ready":      pods.Ready,
			"pod_state":      pods.State,
			"pod_reason":     pods.Reason,
			"pod_checked_at": pods.CheckedAt,
		}).Error
}
