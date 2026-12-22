package controller

import (
	"context"
	"errors"
	"net/http"

	"github.com/launchs-org/runner/model"
)

// deploy は POST /api/v1/workloads/{workload_id}/specs。新しい Spec を送る(デプロイ)。
// 本文は Spec そのもの。入力の誤りの場所に spec. は付かない(image、ports[0].port など)。
// 受け付けたら 202 を返す(反映は reconciler が後で行う)。同じ中身なら、版を作らずに今の Workload を 202 で返す。
func (ctrl *WorkloadController) deploy(writer http.ResponseWriter, request *http.Request) {
	id, ok := workloadIDFrom(writer, request)
	if !ok {
		return
	}
	var body specRequest
	if failure := decodeJSON(writer, request, &body); failure != nil {
		failure.write(writer)
		return
	}
	workload, err := ctrl.workloads.Deploy(request.Context(), id, body.input())
	if err != nil {
		writeDeployError(request.Context(), writer, err)
		return
	}
	writeJSON(writer, http.StatusAccepted, newWorkloadResponse(workload))
}

// writeDeployError は、デプロイのエラーを返す。Workload の作成と違い、Spec が本文の一番上なので、項目の場所に spec. を付けない。
// それ以外のエラーは writeWorkloadError に任せる。
func writeDeployError(ctx context.Context, writer http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, model.ErrSpecTooLarge):
		writeError(writer, http.StatusBadRequest, codeSpecTooLarge, "env と files の合計が 1MiB を超えています",
			fieldDetail{Field: "env", Message: "env の value と files の content の合計を 1MiB 以下にしてください"})
	case errors.Is(err, model.ErrImageNotFound):
		writeError(writer, http.StatusBadRequest, codeImageNotFound, "イメージがレジストリに見つかりません",
			fieldDetail{Field: "image", Message: "イメージの名前とタグを確かめてください"})
	default:
		writeWorkloadError(ctx, writer, err)
	}
}

// rollbackRequest は POST /api/v1/workloads/{workload_id}/rollback の本文。
type rollbackRequest struct {
	Version *int `json:"version"`
}

// rollback は POST /api/v1/workloads/{workload_id}/rollback。動かす版を、指定した版に向け直す。新しい版は作らない。
func (ctrl *WorkloadController) rollback(writer http.ResponseWriter, request *http.Request) {
	id, ok := workloadIDFrom(writer, request)
	if !ok {
		return
	}
	var body rollbackRequest
	if failure := decodeJSON(writer, request, &body); failure != nil {
		failure.write(writer)
		return
	}
	if body.Version == nil {
		writeWorkloadError(request.Context(), writer, model.NewInputError("version", "必須です"))
		return
	}
	workload, err := ctrl.workloads.Rollback(request.Context(), id, *body.Version)
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return
	}
	writeJSON(writer, http.StatusAccepted, newWorkloadResponse(workload))
}
