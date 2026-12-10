package repository

import (
	"context"

	"github.com/google/uuid"

	"github.com/launchs-org/shared/model"
)

// FindDeleting は全 namespace の削除中のデプロイを返す。
func (repo *DeploymentRepository) FindDeleting(ctx context.Context) ([]model.Deployment, error) {
	var deployments []model.Deployment
	err := repo.db.WithContext(ctx).
		Where("status = ?", model.StatusDeleting).
		Find(&deployments).Error
	return deployments, err
}

// Remove は削除中のデプロイの行を消す。削除中でない行は消さない。
func (repo *DeploymentRepository) Remove(ctx context.Context, id uuid.UUID) error {
	return repo.db.WithContext(ctx).
		Where("id = ? AND status = ?", id, model.StatusDeleting).
		Delete(&model.Deployment{}).Error
}
