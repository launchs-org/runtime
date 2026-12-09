package controller

import (
	"net/http"

	"github.com/launchs-org/shared/model"
)

// Create は POST /api/v1/deployments を処理する。
func (ctrl *DeploymentController) Create(writer http.ResponseWriter, request *http.Request) {
	var req model.CreateDeploymentRequest
	if !decodeJSON(writer, request, &req) {
		return
	}

	deployment, err := ctrl.service.Create(request.Context(), req)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusCreated, deployment)
}
