// Package repository は PostgreSQL へのアクセスを担当する。
package repository

import (
	"context"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/launchs-org/shared/model"
)

// DeploymentRepository は deployments テーブルを読み書きする。
type DeploymentRepository struct {
	db *gorm.DB // GORM の接続
}

// NewDeploymentRepository は PostgreSQL に接続して DeploymentRepository を作成する。
func NewDeploymentRepository(url string) (*DeploymentRepository, error) {
	db, err := gorm.Open(postgres.Open(url), &gorm.Config{
		// エラーは呼び出し元でログに出すので、GORM 自体のログは止める
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, err
	}
	return &DeploymentRepository{db: db}, nil
}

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
