// Package service は watcher の業務ロジックを担当する。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/launchs-org/shared/model"
)

// DeploymentStore はデプロイ情報の保存先。
type DeploymentStore interface {
	FindDeleting(ctx context.Context) ([]model.Deployment, error)
	Remove(ctx context.Context, id uuid.UUID) error
}

// Cluster は監視対象のクラスタ。
type Cluster interface {
	Exists(ctx context.Context, deployment model.Deployment) (bool, error)
}

// DeletionService は削除の完了を確認する。
type DeletionService struct {
	store   DeploymentStore // デプロイ情報の保存先
	cluster Cluster         // 監視対象のクラスタ
}

// NewDeletionService は DeletionService を作成する。
func NewDeletionService(store DeploymentStore, cluster Cluster) *DeletionService {
	return &DeletionService{store: store, cluster: cluster}
}

// CompleteDeletions は削除中のデプロイを調べて、クラスタから消え終わったものの行を消す。
// 1 件で失敗しても残りは処理し、起きたエラーをまとめて返す。
func (svc *DeletionService) CompleteDeletions(ctx context.Context) error {
	// クラスタや DB が応答しない場合に止まり続けないようにする
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	deployments, err := svc.store.FindDeleting(ctx)
	if err != nil {
		return fmt.Errorf("削除中のデプロイの取得: %w", err)
	}

	var failures []error
	for _, deployment := range deployments {
		exists, err := svc.cluster.Exists(ctx, deployment)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s の確認: %w", deployment.Name, err))
			continue
		}
		// まだ残っている場合は、次の回でもう一度確認する
		if exists {
			continue
		}
		if err := svc.store.Remove(ctx, deployment.ID); err != nil {
			failures = append(failures, fmt.Errorf("%s の行の削除: %w", deployment.Name, err))
			continue
		}
		slog.Info("削除が完了しました", "id", deployment.ID, "namespace", deployment.Namespace, "name", deployment.Name)
	}
	return errors.Join(failures...)
}
