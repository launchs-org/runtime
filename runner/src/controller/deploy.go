package controller

import (
	"net/http"

	"github.com/launchs-org/runner/base/web"
)

// deploy は POST /api/v1/workloads/{workload_id}/specs。新しい Spec を送る(デプロイ)。
// 本文は Spec そのもの。入力の誤りの場所に spec. は付かない(image、ports[0].port など)。
// 受け付けたら 202 を返す(反映は reconciler が後で行う)。同じ中身なら、版を作らずに今の Workload を 202 で返す。
func (ctrl *WorkloadController) deploy(writer http.ResponseWriter, request *http.Request) {
	id, ok := web.WorkloadIDFrom(writer, request)
	if !ok {
		return
	}
	var body specRequest
	if failure := web.DecodeJSON(writer, request, &body); failure != nil {
		failure.Write(writer)
		return
	}
	workload, err := ctrl.workloads.Deploy(request.Context(), id, body.input())
	if err != nil {
		writeSpecError(request.Context(), writer, err, specFields{tooLarge: "env", image: "image"})
		return
	}
	web.WriteJSON(writer, http.StatusAccepted, newWorkloadResponse(workload, ctrl.domain))
}
