package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/launchs-org/shared/model"
)

// Get は指定した ID のデプロイを返す。無ければ model.ErrNotFound を包んだエラーを返す。
// 一覧と同じく DB の内容を返し、クラスタには問い合わせない。
func (svc *DeploymentService) Get(ctx context.Context, id uuid.UUID) (model.Deployment, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	deployment, err := svc.store.Find(ctx, id, svc.namespace)
	if err != nil {
		return model.Deployment{}, fmt.Errorf("詳細の取得: %w", err)
	}
	return deployment, nil
}
