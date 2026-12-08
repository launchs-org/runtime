// Package service は runner の業務ロジックを担当する。
// HTTP や SQL のことは知らず、interface を通して保存先とクラスタを操作する。
package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/launchs-org/runner/model"
)

// DeploymentStore はデプロイ情報の保存先。
// 本番では PostgreSQL、テストではメモリ上の偽物を使う。
type DeploymentStore interface {
	// CreateInTransaction は登録と apply をまとめて行い、apply が失敗したら登録を取り消す。
	CreateInTransaction(ctx context.Context, deployment *model.Deployment, apply func() error) error
	// UpdateInTransaction は行ロックをかけて change で値を変更し、apply まで成功したら確定する。
	UpdateInTransaction(
		ctx context.Context,
		id uuid.UUID,
		namespace string,
		change func(*model.Deployment) error,
		apply func(*model.Deployment) error,
	) (model.Deployment, error)
}

// Cluster はコンテナを実行するクラスタ。
type Cluster interface {
	CreateDeployment(ctx context.Context, deployment *model.Deployment) error
	UpdateDeployment(ctx context.Context, deployment *model.Deployment) error
	DeleteDeployment(ctx context.Context, deployment *model.Deployment) error
}

// DeploymentService はコンテナの起動、スケーリング、削除を行う。
type DeploymentService struct {
	store       DeploymentStore // デプロイ情報の保存先
	cluster     Cluster         // コンテナの実行先
	namespace   string          // 作成先の namespace
	maxReplicas int32           // レプリカ数の上限
}

// NewDeploymentService は DeploymentService を作成する。
func NewDeploymentService(store DeploymentStore, cluster Cluster, namespace string, maxReplicas int32) *DeploymentService {
	return &DeploymentService{store: store, cluster: cluster, namespace: namespace, maxReplicas: maxReplicas}
}

// Create はコンテナを起動する。処理の順番は次のとおり。
//  1. Deployment を作成する(入力はこのとき検証される)
//  2. トランザクションを開始して DB に登録する
//  3. Kubernetes に Deployment を作成する
//  4. 成功したらコミット、失敗したらロールバックする
func (svc *DeploymentService) Create(ctx context.Context, req model.CreateDeploymentRequest) (model.Deployment, error) {
	// 1. 値の検証は Deployment 自身が行う
	deployment, err := model.NewDeployment(req.Name, svc.namespace, req.Image, req.Replicas, svc.maxReplicas)
	if err != nil {
		return model.Deployment{}, err
	}

	// クライアントが切断しても DB と Kubernetes がずれないように、
	// ここから先はリクエストのキャンセルを引き継がない(代わりに 20 秒で打ち切る)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()

	// 2〜4. 先に DB へ登録することで、同じ名前のリクエストは Kubernetes に届く前に弾かれる
	err = svc.store.CreateInTransaction(ctx, deployment, func() error {
		return svc.cluster.CreateDeployment(ctx, deployment)
	})
	if err != nil {
		return model.Deployment{}, fmt.Errorf("デプロイの作成: %w", err)
	}
	return *deployment, nil
}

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

// Delete はコンテナの削除を指示する。
// 状態を deleting にして返す。行はここでは消さない(削除し終わった確認は watcher の担当。未作成)。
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
