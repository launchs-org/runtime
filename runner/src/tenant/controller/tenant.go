// Package controller は、Tenant の API の入出力を担当する。手順は service に任せる。
package controller

import (
	"context"
	"net/http"
	"time"

	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/tenant/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TenantService は、controller が必要とする Tenant の手順(service.TenantService が満たす)。
type TenantService interface {
	Create(ctx context.Context, name string, quota model.QuotaInput) (model.Tenant, error)
	Get(ctx context.Context, id sharedmodel.TenantID) (model.Tenant, error)
	List(ctx context.Context, limit int, cursor string) (model.TenantPage, error)
	Update(ctx context.Context, id sharedmodel.TenantID, change model.TenantChange) (model.Tenant, error)
	Delete(ctx context.Context, id sharedmodel.TenantID) (model.Tenant, error)
}

// TenantController は Tenant の API(/api/v1/tenants)を担当する。
type TenantController struct {
	tenants TenantService
}

// NewTenantController は TenantController を作る。
func NewTenantController(tenants TenantService) *TenantController {
	return &TenantController{tenants: tenants}
}

// Routes は、Tenant の API の一覧を返す(すべて PaaS の鍵だけ)。
func (ctrl *TenantController) Routes() []web.Route {
	return []web.Route{
		{Pattern: "POST /api/v1/tenants", Handler: ctrl.create},
		{Pattern: "GET /api/v1/tenants", Handler: ctrl.list},
		{Pattern: "GET /api/v1/tenants/{tenant_id}", Handler: ctrl.get},
		{Pattern: "PATCH /api/v1/tenants/{tenant_id}", Handler: ctrl.update},
		{Pattern: "DELETE /api/v1/tenants/{tenant_id}", Handler: ctrl.remove},
	}
}

// quotaBody は、上限の JSON。要求では、省いた項目が nil になる。
type quotaBody struct {
	CPUMillis           *int `json:"cpu_millis"`
	MemoryMiB           *int `json:"memory_mib"`
	EphemeralStorageMiB *int `json:"ephemeral_storage_mib"`
	VolumeGiB           *int `json:"volume_gib"`
	Workloads           *int `json:"workloads"`
}

// input は、要求の上限を model の入力にする。
func (body *quotaBody) input() model.QuotaInput {
	if body == nil {
		return model.QuotaInput{}
	}
	return model.QuotaInput{
		CPUMillis: body.CPUMillis, MemoryMiB: body.MemoryMiB, EphemeralStorageMiB: body.EphemeralStorageMiB,
		VolumeGiB: body.VolumeGiB, Workloads: body.Workloads,
	}
}

// createTenantRequest は POST /api/v1/tenants の本文。
type createTenantRequest struct {
	Name  *string    `json:"name"`
	Quota *quotaBody `json:"quota"`
}

// updateTenantRequest は PATCH /api/v1/tenants/{tenant_id} の本文。
type updateTenantRequest struct {
	Name  *string    `json:"name"`
	Quota *quotaBody `json:"quota"`
}

// tenantQuotaResponse は、応答の上限(すべての項目を返す)。
type tenantQuotaResponse struct {
	CPUMillis           int `json:"cpu_millis"`
	MemoryMiB           int `json:"memory_mib"`
	EphemeralStorageMiB int `json:"ephemeral_storage_mib"`
	VolumeGiB           int `json:"volume_gib"`
	Workloads           int `json:"workloads"`
}

// tenantResponse は Tenant の応答(runner/docs/openapi.yaml の Tenant)。
type tenantResponse struct {
	ID        string              `json:"id"`
	Name      string              `json:"name"`
	Status    string              `json:"status"`
	Reason    *string             `json:"reason"`
	Quota     tenantQuotaResponse `json:"quota"`
	CreatedAt string              `json:"created_at"`
}

// newTenantResponse は Tenant を応答の形にする。
func newTenantResponse(tenant model.Tenant) tenantResponse {
	quota := tenant.Quota()
	return tenantResponse{
		ID: tenant.ID().String(), Name: tenant.Name(), Status: string(tenant.Status()), Reason: tenant.Reason(),
		Quota: tenantQuotaResponse{
			CPUMillis: quota.CPUMillis, MemoryMiB: quota.MemoryMiB, EphemeralStorageMiB: quota.EphemeralStorageMiB,
			VolumeGiB: quota.VolumeGiB, Workloads: quota.Workloads,
		},
		CreatedAt: tenant.CreatedAt().UTC().Format(time.RFC3339Nano),
	}
}

// create は POST /api/v1/tenants。受け付けたら 202 を返す(反映は reconciler が後で行う)。
func (ctrl *TenantController) create(writer http.ResponseWriter, request *http.Request) {
	var body createTenantRequest
	if failure := web.DecodeJSON(writer, request, &body); failure != nil {
		failure.Write(writer)
		return
	}
	if body.Name == nil {
		web.WriteError(writer, http.StatusBadRequest, web.CodeInvalidRequest, "name は必須です",
			web.FieldDetail{Field: "name", Message: "必須です"})
		return
	}
	tenant, err := ctrl.tenants.Create(request.Context(), *body.Name, body.Quota.input())
	if err != nil {
		web.WriteCommonError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, http.StatusAccepted, newTenantResponse(tenant))
}

// get は GET /api/v1/tenants/{tenant_id}。
func (ctrl *TenantController) get(writer http.ResponseWriter, request *http.Request) {
	id, ok := web.TenantIDFrom(writer, request)
	if !ok {
		return
	}
	tenant, err := ctrl.tenants.Get(request.Context(), id)
	if err != nil {
		web.WriteCommonError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, http.StatusOK, newTenantResponse(tenant))
}

// list は GET /api/v1/tenants。limit と cursor で区切る。
func (ctrl *TenantController) list(writer http.ResponseWriter, request *http.Request) {
	limit, ok := web.ListLimit(writer, request, web.DefaultListLimit, web.MaxListLimit)
	if !ok {
		return
	}
	page, err := ctrl.tenants.List(request.Context(), limit, request.URL.Query().Get("cursor"))
	if err != nil {
		web.WriteCommonError(request.Context(), writer, err)
		return
	}
	items := make([]tenantResponse, 0, len(page.Items))
	for _, tenant := range page.Items {
		items = append(items, newTenantResponse(tenant))
	}
	var next *string
	if page.NextCursor != "" {
		next = &page.NextCursor
	}
	web.WriteJSON(writer, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

// update は PATCH /api/v1/tenants/{tenant_id}。送られた項目だけを変える。
func (ctrl *TenantController) update(writer http.ResponseWriter, request *http.Request) {
	id, ok := web.TenantIDFrom(writer, request)
	if !ok {
		return
	}
	var body updateTenantRequest
	if failure := web.DecodeJSON(writer, request, &body); failure != nil {
		failure.Write(writer)
		return
	}
	change := model.TenantChange{Name: body.Name, Quota: body.Quota.input()}
	tenant, err := ctrl.tenants.Update(request.Context(), id, change)
	if err != nil {
		web.WriteCommonError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, http.StatusAccepted, newTenantResponse(tenant))
}

// remove は DELETE /api/v1/tenants/{tenant_id}。削除中の Tenant にも 202 を返す。
func (ctrl *TenantController) remove(writer http.ResponseWriter, request *http.Request) {
	id, ok := web.TenantIDFrom(writer, request)
	if !ok {
		return
	}
	tenant, err := ctrl.tenants.Delete(request.Context(), id)
	if err != nil {
		web.WriteCommonError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, http.StatusAccepted, newTenantResponse(tenant))
}
