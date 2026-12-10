package controller

import "net/http"

// Get は GET /api/v1/deployments/{id} を処理する。
func (ctrl *DeploymentController) Get(writer http.ResponseWriter, request *http.Request) {
	id, ok := parseID(writer, request)
	if !ok {
		return
	}

	deployment, err := ctrl.service.Get(request.Context(), id)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, deployment)
}
