package service

import (
	"context"
	"fmt"
	"time"

	"github.com/launchs-org/shared/model"
)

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
