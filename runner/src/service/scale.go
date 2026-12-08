package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/launchs-org/shared/model"
)

// Scale は起動中のコンテナのレプリカ数を変更する。
// 同じ ID への同時の指示は、行ロックによって 1 件ずつ順番に処理される。
func (svc *DeploymentService) Scale(ctx context.Context, id uuid.UUID, req model.ScaleDeploymentRequest) (model.Deployment, error) {
	// 書き忘れで停止しないように、未指定はエラーにする
	if req.Replicas == nil {
		return model.Deployment{}, fmt.Errorf("%w: replicas を指定してください", model.ErrInvalidInput)
	}

	// 作成と同じく、途中でクライアントが切断しても最後まで実行する
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()

	deployment, err := svc.store.UpdateInTransaction(ctx, id, svc.namespace,
		// 値の検証と変更は Deployment 自身が行う
		func(deployment *model.Deployment) error {
			return deployment.Scale(*req.Replicas, svc.maxReplicas)
		},
		func(deployment *model.Deployment) error {
			return svc.cluster.UpdateDeployment(ctx, deployment)
		},
	)
	// 入力エラーのメッセージは利用者にそのまま返すので、前置きを付けない
	if errors.Is(err, model.ErrInvalidInput) {
		return model.Deployment{}, err
	}
	if err != nil {
		return model.Deployment{}, fmt.Errorf("スケーリング: %w", err)
	}
	return deployment, nil
}
