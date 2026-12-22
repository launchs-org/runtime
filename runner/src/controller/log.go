package controller

import (
	"context"
	"net/http"
	"time"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// LogService は、controller が必要とするログの手順(service.LogService が満たす)。
type LogService interface {
	ListByWorkload(ctx context.Context, id sharedmodel.WorkloadID, input model.LogQueryInput) (model.LogPage, error)
	ListByTenant(ctx context.Context, id sharedmodel.TenantID, input model.LogQueryInput) (model.LogPage, error)
}

// LogController はログの API を担当する。
type LogController struct {
	logs LogService
}

// NewLogController は LogController を作る。
func NewLogController(logs LogService) *LogController {
	return &LogController{logs: logs}
}

// logResponse はログの1行の応答(runner/docs/openapi.yaml の LogEntry)。
type logResponse struct {
	Time        string `json:"time"`
	WorkloadID  string `json:"workload_id,omitempty"` // Tenant のログの API だけで返す
	Instance    string `json:"instance"`
	SpecVersion int    `json:"spec_version"`
	Stream      string `json:"stream"`
	Message     string `json:"message"`
	Partial     bool   `json:"partial"`
}

// listByWorkload は GET /api/v1/workloads/{workload_id}/logs。
func (ctrl *LogController) listByWorkload(writer http.ResponseWriter, request *http.Request) {
	id, ok := workloadIDFrom(writer, request)
	if !ok {
		return
	}
	input, ok := logInputFrom(writer, request)
	if !ok {
		return
	}
	page, err := ctrl.logs.ListByWorkload(request.Context(), id, input)
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return
	}
	writeLogPage(writer, page, false)
}

// listByTenant は GET /api/v1/tenants/{tenant_id}/logs。
func (ctrl *LogController) listByTenant(writer http.ResponseWriter, request *http.Request) {
	id, ok := tenantIDFrom(writer, request)
	if !ok {
		return
	}
	input, ok := logInputFrom(writer, request)
	if !ok {
		return
	}
	// 追尾は Workload のログの API だけなので、Tenant では指定そのものを見ない
	input.Follow = ""
	page, err := ctrl.logs.ListByTenant(request.Context(), id, input)
	if err != nil {
		writeTenantError(request.Context(), writer, err)
		return
	}
	writeLogPage(writer, page, true)
}

// logInputFrom は、クエリから絞り込みの値を読む。値の確認は model が行う。
func logInputFrom(writer http.ResponseWriter, request *http.Request) (model.LogQueryInput, bool) {
	limit, ok := listLimit(writer, request, model.DefaultLogLimit, model.MaxLogLimit)
	if !ok {
		return model.LogQueryInput{}, false
	}
	query := request.URL.Query()
	return model.LogQueryInput{
		Since: query.Get("since"), Until: query.Get("until"), Instance: query.Get("instance"),
		Stream: query.Get("stream"), WorkloadID: query.Get("workload_id"), Cursor: query.Get("cursor"),
		Follow: query.Get("follow"), Limit: limit,
	}, true
}

// writeLogPage は、ログの1ページを返す。
func writeLogPage(writer http.ResponseWriter, page model.LogPage, withWorkloadID bool) {
	items := make([]logResponse, 0, len(page.Items))
	for _, entry := range page.Items {
		item := logResponse{
			Time: entry.Time.UTC().Format(time.RFC3339Nano), Instance: entry.Instance, SpecVersion: entry.SpecVersion,
			Stream: string(entry.Stream), Message: entry.Message, Partial: entry.Partial,
		}
		if withWorkloadID {
			item.WorkloadID = entry.WorkloadID.String()
		}
		items = append(items, item)
	}
	writeJSON(writer, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor(page.NextCursor)})
}
