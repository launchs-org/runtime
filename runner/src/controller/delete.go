package controller

import "net/http"

// Delete は DELETE /api/v1/deployments/{id} を処理する。
func (ctrl *DeploymentController) Delete(writer http.ResponseWriter, request *http.Request) {
	id, ok := parseID(writer, request)
	if !ok {
		return
	}

	deployment, err := ctrl.service.Delete(request.Context(), id)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	// 削除はまだ終わっていないので 202(受け付けた)にする
	writeJSON(writer, http.StatusAccepted, deployment)
}
