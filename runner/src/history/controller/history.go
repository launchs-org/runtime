// Package controller は、状態の履歴と、終わった Instance の API の入出力を担当する。手順は service に任せる。
package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/history/model"
)

// HistoryService は、controller が必要とする履歴の手順(service.HistoryService が満たす)。
type HistoryService interface {
	ListEvents(ctx context.Context, query model.HistoryQuery) (model.HistoryPage[model.WorkloadEvent], error)
	ListExits(ctx context.Context, query model.HistoryQuery) (model.HistoryPage[model.InstanceExit], error)
}

// HistoryController は、状態の履歴と、終わった Instance の API を担当する。
type HistoryController struct {
	history HistoryService
}

// NewHistoryController は HistoryController を作る。
func NewHistoryController(history HistoryService) *HistoryController {
	return &HistoryController{history: history}
}

// Routes は、履歴の API の一覧を返す。Workload の鍵でも、読む権限があれば使える。
func (ctrl *HistoryController) Routes() []web.Route {
	return []web.Route{
		{Pattern: "GET /api/v1/workloads/{workload_id}/events", Handler: ctrl.listEvents, Action: rule.ActionRead},
		{Pattern: "GET /api/v1/workloads/{workload_id}/instance-exits", Handler: ctrl.listExits, Action: rule.ActionRead},
	}
}

// workloadEventResponse は、状態の履歴の1件の応答(runner/docs/openapi.yaml の WorkloadEvent)。
type workloadEventResponse struct {
	Time               string          `json:"time"`
	PreviousStatus     *string         `json:"previous_status"`
	PreviousReadyCount *int            `json:"previous_ready_count"`
	Status             string          `json:"status"`
	ReadyCount         int             `json:"ready_count"`
	Count              *int            `json:"count"`
	SpecVersion        int             `json:"spec_version"`
	RestartGeneration  *int            `json:"restart_generation"`
	Reasons            json.RawMessage `json:"reasons"`
}

// instanceExitResponse は、終わった Instance の1件の応答(runner/docs/openapi.yaml の InstanceExit)。
type instanceExitResponse struct {
	Instance    string  `json:"instance"`
	SpecVersion int     `json:"spec_version"`
	StartedAt   *string `json:"started_at"`
	FinishedAt  string  `json:"finished_at"`
	ExitCode    *int    `json:"exit_code"`
	Reason      string  `json:"reason"`
}

// listEvents は GET /api/v1/workloads/{workload_id}/events。
func (ctrl *HistoryController) listEvents(writer http.ResponseWriter, request *http.Request) {
	query, ok := historyQueryFrom(writer, request)
	if !ok {
		return
	}
	page, err := ctrl.history.ListEvents(request.Context(), query)
	if err != nil {
		web.WriteCommonError(request.Context(), writer, err)
		return
	}
	items := make([]workloadEventResponse, 0, len(page.Items))
	for _, event := range page.Items {
		items = append(items, workloadEventResponse{
			Time: event.Time.UTC().Format(time.RFC3339Nano), PreviousStatus: event.PreviousStatus, PreviousReadyCount: event.PreviousReadyCount,
			Status: event.Status, ReadyCount: event.ReadyCount, Count: event.Count, SpecVersion: event.SpecVersion,
			RestartGeneration: event.RestartGeneration, Reasons: event.Reasons,
		})
	}
	web.WriteJSON(writer, http.StatusOK, map[string]any{"items": items, "next_cursor": web.NextCursor(page.NextCursor)})
}

// listExits は GET /api/v1/workloads/{workload_id}/instance-exits。
func (ctrl *HistoryController) listExits(writer http.ResponseWriter, request *http.Request) {
	query, ok := historyQueryFrom(writer, request)
	if !ok {
		return
	}
	page, err := ctrl.history.ListExits(request.Context(), query)
	if err != nil {
		web.WriteCommonError(request.Context(), writer, err)
		return
	}
	items := make([]instanceExitResponse, 0, len(page.Items))
	for _, exit := range page.Items {
		item := instanceExitResponse{
			Instance: exit.Instance, SpecVersion: exit.SpecVersion, FinishedAt: exit.FinishedAt.UTC().Format(time.RFC3339Nano),
			ExitCode: exit.ExitCode, Reason: exit.Reason,
		}
		if exit.StartedAt != nil {
			text := exit.StartedAt.UTC().Format(time.RFC3339Nano)
			item.StartedAt = &text
		}
		items = append(items, item)
	}
	web.WriteJSON(writer, http.StatusOK, map[string]any{"items": items, "next_cursor": web.NextCursor(page.NextCursor)})
}

// historyQueryFrom は、パスとクエリから、履歴の一覧の条件を読む。正しくなければ応答を書いて false を返す。
func historyQueryFrom(writer http.ResponseWriter, request *http.Request) (model.HistoryQuery, bool) {
	id, ok := web.WorkloadIDFrom(writer, request)
	if !ok {
		return model.HistoryQuery{}, false
	}
	limit, ok := web.ListLimit(writer, request, model.DefaultHistoryLimit, model.MaxHistoryLimit)
	if !ok {
		return model.HistoryQuery{}, false
	}
	query, err := model.NewHistoryQuery(id, limit, request.URL.Query().Get("cursor"))
	if err != nil {
		web.WriteCommonError(request.Context(), writer, err)
		return model.HistoryQuery{}, false
	}
	return query, true
}
