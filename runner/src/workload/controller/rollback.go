package controller

import (
	"net/http"

	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/workload/model"
)

// rollbackRequest は POST /api/v1/workloads/{workload_id}/rollback の本文。
type rollbackRequest struct {
	Version *int `json:"version"`
}

// rollback は POST /api/v1/workloads/{workload_id}/rollback。動かす版を、指定した版に向け直す。新しい版は作らない。
func (ctrl *WorkloadController) rollback(writer http.ResponseWriter, request *http.Request) {
	id, ok := web.WorkloadIDFrom(writer, request)
	if !ok {
		return
	}
	var body rollbackRequest
	if failure := web.DecodeJSON(writer, request, &body); failure != nil {
		failure.Write(writer)
		return
	}
	version, err := model.NewSpecVersion(body.Version)
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return
	}
	workload, err := ctrl.workloads.Rollback(request.Context(), id, version)
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, http.StatusAccepted, newWorkloadResponse(workload, ctrl.domain))
}
