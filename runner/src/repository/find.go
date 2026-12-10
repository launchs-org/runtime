package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/launchs-org/shared/model"
)

// List は指定した namespace のデプロイを、作成が古い順に返す。
// 削除中(deleting)のものも含める。消え終わるまで同じ名前は使えないので、利用者に見えている方がよい。
func (repo *DeploymentRepository) List(ctx context.Context, namespace string) ([]model.Deployment, error) {
	// 0 件のときに JSON が null ではなく [] になるように、空のスライスで始める
	deployments := []model.Deployment{}
	err := repo.db.WithContext(ctx).
		Where("namespace = ?", namespace).
		// 作成日時が同じ場合でも順番が変わらないように、ID(発行順に並ぶ UUID v7)でも並べる
		Order("created_at, id").
		Find(&deployments).Error
	if err != nil {
		return nil, err
	}
	return deployments, nil
}

// Find は指定した ID のデプロイを返す。
// 他の namespace のデプロイは見えないようにする。無ければ model.ErrNotFound を返す。
// 読むだけなのでロックはかけない。
func (repo *DeploymentRepository) Find(ctx context.Context, id uuid.UUID, namespace string) (model.Deployment, error) {
	var deployment model.Deployment
	err := repo.db.WithContext(ctx).
		Where("id = ? AND namespace = ?", id, namespace).
		First(&deployment).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Deployment{}, model.ErrNotFound
	}
	if err != nil {
		return model.Deployment{}, err
	}
	return deployment, nil
}
