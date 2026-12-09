package controller

import (
	"net/http"

	"github.com/launchs-org/shared/model"
)

// Scale は PATCH /api/v1/deployments/{id} を処理する。
func (ctrl *DeploymentController) Scale(writer http.ResponseWriter, request *http.Request) {
	id, ok := parseID(writer, request)
	if !ok {
		return
	}

	var req model.ScaleDeploymentRequest
	if !decodeJSON(writer, request, &req) {
		return
	}

	deployment, err := ctrl.service.Scale(request.Context(), id, req)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, deployment)
}
