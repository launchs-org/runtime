package controller

import (
	"context"
	"net/http"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// InstanceService は、controller が必要とする Instance の手順(service.InstanceService が満たす)。
type InstanceService interface {
	List(ctx context.Context, id sharedmodel.WorkloadID) ([]model.Instance, error)
}

// InstanceController は Instance の API を担当する。
type InstanceController struct {
	instances InstanceService
}

// NewInstanceController は InstanceController を作る。
func NewInstanceController(instances InstanceService) *InstanceController {
	return &InstanceController{instances: instances}
}

// list は GET /api/v1/workloads/{workload_id}/instances。
func (ctrl *InstanceController) list(writer http.ResponseWriter, request *http.Request) {
	id, ok := workloadIDFrom(writer, request)
	if !ok {
		return
	}
	instances, err := ctrl.instances.List(request.Context(), id)
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return
	}
	items := make([]instanceResponse, 0, len(instances))
	for _, instance := range instances {
		items = append(items, newInstanceResponse(instance))
	}
	writeJSON(writer, http.StatusOK, map[string]any{"items": items})
}
