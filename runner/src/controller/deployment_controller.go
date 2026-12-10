// Package controller は HTTP のリクエストとレスポンスを担当する。
// 業務ロジックは持たず、service を呼んで結果を HTTP に変換する。
//
// 操作ごとにファイルを分けている(create.go / list.go / get.go / scale.go / delete.go)。
// 共通の読み込みは request.go、エラーの返し方は response.go にある。
package controller

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/launchs-org/shared/model"
)

// DeploymentService はデプロイを操作する処理。service がこれを満たす。
type DeploymentService interface {
	Create(ctx context.Context, req model.CreateDeploymentRequest) (model.Deployment, error)
	List(ctx context.Context) ([]model.Deployment, error)
	Get(ctx context.Context, id uuid.UUID) (model.Deployment, error)
	Scale(ctx context.Context, id uuid.UUID, req model.ScaleDeploymentRequest) (model.Deployment, error)
	Delete(ctx context.Context, id uuid.UUID) (model.Deployment, error)
}

// DeploymentController はデプロイ API のハンドラー。
type DeploymentController struct {
	service DeploymentService // 業務ロジックの呼び出し先
}

// NewDeploymentController は DeploymentController を作成する。
func NewDeploymentController(service DeploymentService) *DeploymentController {
	return &DeploymentController{service: service}
}

// Register はルーティングを登録する。
func (ctrl *DeploymentController) Register(mux *http.ServeMux) {
	// メソッドも指定しているので、違うメソッドは自動で 405 になる
	mux.HandleFunc("POST /api/v1/deployments", ctrl.Create)
	mux.HandleFunc("GET /api/v1/deployments", ctrl.List)
	mux.HandleFunc("GET /api/v1/deployments/{id}", ctrl.Get)
	mux.HandleFunc("PATCH /api/v1/deployments/{id}", ctrl.Scale)
	mux.HandleFunc("DELETE /api/v1/deployments/{id}", ctrl.Delete)
}
