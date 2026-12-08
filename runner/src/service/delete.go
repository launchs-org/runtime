package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/launchs-org/shared/model"
)

// Delete はコンテナの削除を指示する。
// 状態を deleting にして返す。行はここでは消さず、削除し終わったことを確認した watcher が消す。
// 行が残る間は同じ名前で起動できない。削除中にもう一度呼ぶと、削除の指示を再送する。
func (svc *DeploymentService) Delete(ctx context.Context, id uuid.UUID) (model.Deployment, error) {
	// 作成と同じく、途中でクライアントが切断しても最後まで実行する
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()

	deployment, err := svc.store.UpdateInTransaction(ctx, id, svc.namespace,
		func(deployment *model.Deployment) error {
			deployment.MarkDeleting()
			return nil
		},
		func(deployment *model.Deployment) error {
			return svc.cluster.DeleteDeployment(ctx, deployment)
		},
	)
	if err != nil {
		return model.Deployment{}, fmt.Errorf("削除: %w", err)
	}
	return deployment, nil
}
