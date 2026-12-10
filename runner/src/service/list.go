package service

import (
	"context"
	"fmt"
	"time"

	"github.com/launchs-org/shared/model"
)

// readTimeout は一覧と詳細の取得にかける時間の上限。
// 読むだけなので、クライアントが切断したら途中でやめてよい(作成や変更と違い WithoutCancel にしない)。
const readTimeout = 10 * time.Second

// List は runner の namespace のデプロイを、作成が古い順に返す。
// 返すのは DB の内容で、クラスタには問い合わせない(Pod の起動状態は含まない)。
func (svc *DeploymentService) List(ctx context.Context) ([]model.Deployment, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	deployments, err := svc.store.List(ctx, svc.namespace)
	if err != nil {
		return nil, fmt.Errorf("一覧の取得: %w", err)
	}
	return deployments, nil
}
