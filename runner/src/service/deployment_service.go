// Package service は runner の業務ロジックを担当する。
// HTTP や SQL のことは知らず、interface を通して保存先とクラスタを操作する。
//
// 操作ごとにファイルを分けている(create.go / list.go / get.go / scale.go / delete.go)。
package service

import (
	"context"

	"github.com/google/uuid"

	"github.com/launchs-org/shared/model"
)

// DeploymentStore はデプロイ情報の保存先。
// 本番では PostgreSQL、テストではメモリ上の偽物を使う。
type DeploymentStore interface {
	// CreateInTransaction は登録と apply をまとめて行い、apply が失敗したら登録を取り消す。
	CreateInTransaction(ctx context.Context, deployment *model.Deployment, apply func() error) error
	// List は namespace のデプロイを作成が古い順に返す。
	List(ctx context.Context, namespace string) ([]model.Deployment, error)
	// Find は ID と namespace が一致するデプロイを返す。無ければ model.ErrNotFound を返す。
	Find(ctx context.Context, id uuid.UUID, namespace string) (model.Deployment, error)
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

// DeploymentService はコンテナの起動、一覧と詳細の取得、スケーリング、削除を行う。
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
