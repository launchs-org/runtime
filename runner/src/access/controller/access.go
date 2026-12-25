// Package controller は、アクセスログの API の入出力を担当する。手順は service に任せる。
package controller

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/launchs-org/runner/access/model"
	"github.com/launchs-org/runner/base/web"
	sharedmodel "github.com/launchs-org/shared/model"
)

// AccessService は、controller が必要とするアクセスログの手順(service.AccessService が満たす)。
type AccessService interface {
	List(ctx context.Context, id sharedmodel.RouteID, input model.QueryInput) (model.Page, error)
}

// AccessController はアクセスログの API を担当する。
type AccessController struct {
	accesses AccessService
}

// NewAccessController は AccessController を作る。
func NewAccessController(accesses AccessService) *AccessController {
	return &AccessController{accesses: accesses}
}

// Routes は、アクセスログの API の一覧を返す。接続元の IP を含むので、Workload の鍵では使えない(Action を付けない)。
func (ctrl *AccessController) Routes() []web.Route {
	return []web.Route{
		{Pattern: "GET /api/v1/routes/{route_id}/access-logs", Handler: ctrl.list},
	}
}

// accessResponse は、アクセスログの1件の応答(runner/docs/openapi.yaml の AccessLogEntry)。
type accessResponse struct {
	Time       string  `json:"time"`
	WorkloadID string  `json:"workload_id"`
	Method     string  `json:"method"`
	Host       string  `json:"host"`
	Path       string  `json:"path"`
	Status     int     `json:"status"`
	DurationMS float64 `json:"duration_ms"`
	SentBytes  int64   `json:"sent_bytes"`
	ClientIP   *string `json:"client_ip"`
}

// list は GET /api/v1/routes/{route_id}/access-logs。
func (ctrl *AccessController) list(writer http.ResponseWriter, request *http.Request) {
	id, err := model.ParseRouteID(request.PathValue("route_id"))
	if err != nil {
		writeAccessError(request.Context(), writer, err)
		return
	}
	limit, ok := web.ListLimit(writer, request, model.DefaultLimit, model.MaxLimit)
	if !ok {
		return
	}
	query := request.URL.Query()
	page, err := ctrl.accesses.List(request.Context(), id, model.QueryInput{
		Since: query.Get("since"), Until: query.Get("until"), Status: query.Get("status"), Path: query.Get("path"),
		Cursor: query.Get("cursor"), Limit: limit,
	})
	if err != nil {
		writeAccessError(request.Context(), writer, err)
		return
	}
	items := make([]accessResponse, 0, len(page.Items))
	for _, entry := range page.Items {
		items = append(items, accessResponse{
			Time: entry.Time.UTC().Format(time.RFC3339Nano), WorkloadID: entry.WorkloadID.String(), Method: entry.Method, Host: entry.Host, Path: entry.Path,
			Status: entry.Status, DurationMS: float64(entry.Duration.Microseconds()) / 1000, SentBytes: entry.SentBytes, ClientIP: entry.ClientIP,
		})
	}
	web.WriteJSON(writer, http.StatusOK, map[string]any{"items": items, "next_cursor": web.NextCursor(page.NextCursor)})
}

// writeAccessError は、エラーを応答にする。
func writeAccessError(ctx context.Context, writer http.ResponseWriter, err error) {
	if errors.Is(err, model.ErrRouteNotFound) {
		web.WriteError(writer, http.StatusNotFound, web.CodeNotFound, "Route が見つかりません")
		return
	}
	web.WriteCommonError(ctx, writer, err)
}
