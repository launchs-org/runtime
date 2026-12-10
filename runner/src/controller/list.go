package controller

import (
	"net/http"

	"github.com/launchs-org/shared/model"
)

// listResponse は一覧 API のレスポンス。
// 配列をそのまま返さずに包んでおくと、後でページ送りの情報などを足しても互換性を保てる。
type listResponse struct {
	Items []model.Deployment `json:"items"` // デプロイの一覧(作成が古い順)
}

// List は GET /api/v1/deployments を処理する。
func (ctrl *DeploymentController) List(writer http.ResponseWriter, request *http.Request) {
	deployments, err := ctrl.service.List(request.Context())
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, listResponse{Items: deployments})
}
