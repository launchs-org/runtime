package controller

import (
	"context"
	"net/http"
	"time"

	"github.com/launchs-org/runner/base/rule"

	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/workload/model"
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

// Routes は、Instance の API の一覧を返す。
func (ctrl *InstanceController) Routes() []web.Route {
	return []web.Route{{Pattern: "GET /api/v1/workloads/{workload_id}/instances", Handler: ctrl.list, Action: rule.ActionRead}}
}

// list は GET /api/v1/workloads/{workload_id}/instances。
func (ctrl *InstanceController) list(writer http.ResponseWriter, request *http.Request) {
	id, ok := web.WorkloadIDFrom(writer, request)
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
	web.WriteJSON(writer, http.StatusOK, map[string]any{"items": items})
}

// instanceResponse は Instance の応答(runner/docs/openapi.yaml の Instance)。
type instanceResponse struct {
	ID          string  `json:"id"`
	SpecVersion int     `json:"spec_version"`
	State       string  `json:"state"`
	Restarts    int     `json:"restarts"`
	StartedAt   *string `json:"started_at"`
	LastError   *string `json:"last_error"`
}

// newInstanceResponse は Instance を応答の形にする。
func newInstanceResponse(instance model.Instance) instanceResponse {
	var startedAt *string
	if instance.StartedAt != nil {
		text := instance.StartedAt.UTC().Format(time.RFC3339Nano)
		startedAt = &text
	}
	return instanceResponse{
		ID: instance.ID, SpecVersion: instance.SpecVersion, State: string(instance.State), Restarts: instance.Restarts,
		StartedAt: startedAt, LastError: instance.LastError,
	}
}
