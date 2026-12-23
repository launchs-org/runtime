// Package controller は、Route の API の入出力を担当する。手順は service に任せる。
package controller

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/route/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// RouteService は、controller が必要とする Route の手順(service.RouteService が満たす)。
type RouteService interface {
	Create(ctx context.Context, tenantID sharedmodel.TenantID, input model.RouteInput) (model.Route, error)
	Get(ctx context.Context, id sharedmodel.RouteID) (model.Route, error)
	List(ctx context.Context, query model.RouteQuery, cursor string) (model.RoutePage, error)
	Retarget(ctx context.Context, id sharedmodel.RouteID, change model.RouteChange) (model.Route, error)
	Delete(ctx context.Context, id sharedmodel.RouteID) (model.Route, error)
}

// RouteController は Route の API を担当する。
type RouteController struct {
	routes RouteService
}

// NewRouteController は RouteController を作る。
func NewRouteController(routes RouteService) *RouteController {
	return &RouteController{routes: routes}
}

// Routes は、Route の API の一覧を返す(すべて PaaS の鍵だけ)。
func (ctrl *RouteController) Routes() []web.Route {
	return []web.Route{
		{Pattern: "POST /api/v1/tenants/{tenant_id}/routes", Handler: ctrl.create},
		{Pattern: "GET /api/v1/tenants/{tenant_id}/routes", Handler: ctrl.list},
		{Pattern: "GET /api/v1/routes/{route_id}", Handler: ctrl.get},
		{Pattern: "PATCH /api/v1/routes/{route_id}", Handler: ctrl.retarget},
		{Pattern: "DELETE /api/v1/routes/{route_id}", Handler: ctrl.remove},
	}
}

// createRouteRequest は Route の作成の本文。
type createRouteRequest struct {
	Host       string `json:"host"`
	Path       string `json:"path"`
	WorkloadID string `json:"workload_id"`
	Port       string `json:"port"`
}

// retargetRouteRequest は付け替えの本文。
type retargetRouteRequest struct {
	WorkloadID *string `json:"workload_id"`
	Port       *string `json:"port"`
}

// routeResponse は Route の応答(runner/docs/openapi.yaml の Route)。
type routeResponse struct {
	ID         string  `json:"id"`
	TenantID   string  `json:"tenant_id"`
	Host       string  `json:"host"`
	Path       string  `json:"path"`
	WorkloadID string  `json:"workload_id"`
	Port       string  `json:"port"`
	Status     string  `json:"status"`
	Reason     *string `json:"reason"`
	CreatedAt  string  `json:"created_at"`
}

// newRouteResponse は Route を応答の形にする。
func newRouteResponse(route model.Route) routeResponse {
	record := route.Record()
	return routeResponse{
		ID: record.ID.String(), TenantID: record.TenantID.String(), Host: record.Host, Path: record.Path,
		WorkloadID: record.WorkloadID.String(), Port: record.Port,
		Status: string(route.Status()), Reason: route.Reason(), CreatedAt: record.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
}

// create は POST /api/v1/tenants/{tenant_id}/routes。
func (ctrl *RouteController) create(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := web.TenantIDFrom(writer, request)
	if !ok {
		return
	}
	var body createRouteRequest
	if failure := web.DecodeJSON(writer, request, &body); failure != nil {
		failure.Write(writer)
		return
	}
	route, err := ctrl.routes.Create(request.Context(), tenantID, model.RouteInput(body))
	respondRoute(writer, request, http.StatusAccepted, route, err)
}

// get は GET /api/v1/routes/{route_id}。
func (ctrl *RouteController) get(writer http.ResponseWriter, request *http.Request) {
	id, ok := routeIDFrom(writer, request)
	if !ok {
		return
	}
	route, err := ctrl.routes.Get(request.Context(), id)
	respondRoute(writer, request, http.StatusOK, route, err)
}

// list は GET /api/v1/tenants/{tenant_id}/routes。workload_id で、向け先を絞れる。
func (ctrl *RouteController) list(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := web.TenantIDFrom(writer, request)
	if !ok {
		return
	}
	limit, ok := web.ListLimit(writer, request, web.DefaultListLimit, web.MaxListLimit)
	if !ok {
		return
	}
	query := model.RouteQuery{TenantID: tenantID, Limit: limit}
	if raw := request.URL.Query().Get("workload_id"); raw != "" {
		workloadID, err := rule.ParseWorkloadID(raw)
		if err != nil {
			writeRouteError(request.Context(), writer, rule.NewInputError("workload_id", "Workload の ID(UUID)にしてください"))
			return
		}
		query.WorkloadID = workloadID
	}
	page, err := ctrl.routes.List(request.Context(), query, request.URL.Query().Get("cursor"))
	if err != nil {
		writeRouteError(request.Context(), writer, err)
		return
	}
	items := make([]routeResponse, 0, len(page.Items))
	for _, route := range page.Items {
		items = append(items, newRouteResponse(route))
	}
	web.WriteJSON(writer, http.StatusOK, map[string]any{"items": items, "next_cursor": web.NextCursor(page.NextCursor)})
}

// retarget は PATCH /api/v1/routes/{route_id}。
func (ctrl *RouteController) retarget(writer http.ResponseWriter, request *http.Request) {
	id, ok := routeIDFrom(writer, request)
	if !ok {
		return
	}
	var body retargetRouteRequest
	if failure := web.DecodeJSON(writer, request, &body); failure != nil {
		failure.Write(writer)
		return
	}
	route, err := ctrl.routes.Retarget(request.Context(), id, model.RouteChange(body))
	respondRoute(writer, request, http.StatusAccepted, route, err)
}

// remove は DELETE /api/v1/routes/{route_id}。
func (ctrl *RouteController) remove(writer http.ResponseWriter, request *http.Request) {
	id, ok := routeIDFrom(writer, request)
	if !ok {
		return
	}
	route, err := ctrl.routes.Delete(request.Context(), id)
	respondRoute(writer, request, http.StatusAccepted, route, err)
}

// respondRoute は、手順の結果を、Route かエラーの応答にする。
func respondRoute(writer http.ResponseWriter, request *http.Request, status int, route model.Route, err error) {
	if err != nil {
		writeRouteError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, status, newRouteResponse(route))
}

// routeIDFrom は、パスの route_id を読む。
func routeIDFrom(writer http.ResponseWriter, request *http.Request) (sharedmodel.RouteID, bool) {
	id, err := model.ParseRouteID(request.PathValue("route_id"))
	if err != nil {
		writeRouteError(request.Context(), writer, err)
		return "", false
	}
	return id, true
}

// writeRouteError は、Route に関わるエラーを HTTP の番号とエラーの形にする。
// 向け先の Workload のエラー(無い、削除中)と、それ以外は、web.WriteCommonError に任せる。
func writeRouteError(ctx context.Context, writer http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, model.ErrRouteNotFound):
		web.WriteError(writer, http.StatusNotFound, web.CodeNotFound, "Route が見つかりません")
	case errors.Is(err, model.ErrRouteDeleting):
		web.WriteError(writer, http.StatusConflict, web.CodeDeleting, "Route は削除中なので変えられません")
	case errors.Is(err, model.ErrHostTaken):
		web.WriteError(writer, http.StatusConflict, web.CodeHostTaken, "この host は他の Tenant が使っています")
	case errors.Is(err, model.ErrRouteConflict):
		web.WriteError(writer, http.StatusConflict, web.CodeRouteConflict, "同じ host と path の Route があります(削除中のものも含みます)")
	case errors.Is(err, model.ErrRouteTargetIsJob):
		web.WriteError(writer, http.StatusConflict, web.CodeRouteTargetIsJob, "Route は job に向けられません")
	default:
		web.WriteCommonError(ctx, writer, err)
	}
}
