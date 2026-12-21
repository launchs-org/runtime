package controller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// 一覧の件数の範囲(runner/docs/openapi.yaml の Limit と SpecLimit)。
// Spec の一覧は1件が大きい(env と files を含む)ので、小さくする。
const (
	defaultListLimit     = 100
	maxListLimit         = 500
	defaultSpecListLimit = 10
	maxSpecListLimit     = 20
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
	if failure := decodeJSON(writer, request, &body); failure != nil {
		failure.write(writer)
		return
	}
	if body.Name == nil {
		writeError(writer, http.StatusBadRequest, codeInvalidRequest, "name は必須です",
			fieldDetail{Field: "name", Message: "必須です"})
		return
	}
	tenant, err := ctrl.tenants.Create(request.Context(), *body.Name, body.Quota.input())
	if err != nil {
		writeTenantError(request.Context(), writer, err)
		return
	}
	writeJSON(writer, http.StatusAccepted, newTenantResponse(tenant))
}

// get は GET /api/v1/tenants/{tenant_id}。
func (ctrl *TenantController) get(writer http.ResponseWriter, request *http.Request) {
	id, ok := tenantIDFrom(writer, request)
	if !ok {
		return
	}
	tenant, err := ctrl.tenants.Get(request.Context(), id)
	if err != nil {
		writeTenantError(request.Context(), writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, newTenantResponse(tenant))
}

// list は GET /api/v1/tenants。limit と cursor で区切る。
func (ctrl *TenantController) list(writer http.ResponseWriter, request *http.Request) {
	limit, ok := listLimit(writer, request, defaultListLimit, maxListLimit)
	if !ok {
		return
	}
	page, err := ctrl.tenants.List(request.Context(), limit, request.URL.Query().Get("cursor"))
	if err != nil {
		writeTenantError(request.Context(), writer, err)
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
	writeJSON(writer, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

// update は PATCH /api/v1/tenants/{tenant_id}。送られた項目だけを変える。
func (ctrl *TenantController) update(writer http.ResponseWriter, request *http.Request) {
	id, ok := tenantIDFrom(writer, request)
	if !ok {
		return
	}
	var body updateTenantRequest
	if failure := decodeJSON(writer, request, &body); failure != nil {
		failure.write(writer)
		return
	}
	change := model.TenantChange{Name: body.Name, Quota: body.Quota.input()}
	tenant, err := ctrl.tenants.Update(request.Context(), id, change)
	if err != nil {
		writeTenantError(request.Context(), writer, err)
		return
	}
	writeJSON(writer, http.StatusAccepted, newTenantResponse(tenant))
}

// remove は DELETE /api/v1/tenants/{tenant_id}。削除中の Tenant にも 202 を返す。
func (ctrl *TenantController) remove(writer http.ResponseWriter, request *http.Request) {
	id, ok := tenantIDFrom(writer, request)
	if !ok {
		return
	}
	tenant, err := ctrl.tenants.Delete(request.Context(), id)
	if err != nil {
		writeTenantError(request.Context(), writer, err)
		return
	}
	writeJSON(writer, http.StatusAccepted, newTenantResponse(tenant))
}

// tenantIDFrom は、パスの tenant_id を読む。UUID でなければ、あり得ない ID なので 404 を返す。
func tenantIDFrom(writer http.ResponseWriter, request *http.Request) (sharedmodel.TenantID, bool) {
	id, err := model.ParseTenantID(request.PathValue("tenant_id"))
	if err != nil {
		writeTenantError(request.Context(), writer, err)
		return "", false
	}
	return id, true
}

// listLimit は、クエリの limit を読む。省けば fallback、1 未満か maximum を超えれば 400 を返す。
func listLimit(writer http.ResponseWriter, request *http.Request, fallback, maximum int) (int, bool) {
	raw := request.URL.Query().Get("limit")
	if raw == "" {
		return fallback, true
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > maximum {
		message := fmt.Sprintf("1 以上 %d 以下の整数にしてください", maximum)
		writeError(writer, http.StatusBadRequest, codeInvalidRequest, "limit は "+message, fieldDetail{Field: "limit", Message: message})
		return 0, false
	}
	return limit, true
}

// writeTenantError は、service のエラーを HTTP の番号とエラーの形にする。
// エラーの code への対応は、controller だけが持つ(dev-docs/conventions.md)。
func writeTenantError(ctx context.Context, writer http.ResponseWriter, err error) {
	var inputErr *model.InputError
	switch {
	case errors.As(err, &inputErr):
		writeError(writer, http.StatusBadRequest, codeInvalidRequest, "入力が正しくありません", limitDetails(inputErr.Problems)...)
	case errors.Is(err, model.ErrInvalidCursor):
		writeError(writer, http.StatusBadRequest, codeInvalidRequest, "cursor が正しくありません",
			fieldDetail{Field: "cursor", Message: "前の応答の next_cursor をそのまま渡してください"})
	case errors.Is(err, model.ErrTenantNotFound):
		writeError(writer, http.StatusNotFound, codeNotFound, "Tenant が見つかりません")
	case errors.Is(err, model.ErrTenantDeleting):
		writeError(writer, http.StatusConflict, codeDeleting, "Tenant は削除中なので変えられません")
	default:
		// 原因はログにだけ出す(DB の中の様子を応答に出さない)
		slog.ErrorContext(ctx, "API の処理に失敗しました", "error", err)
		writeError(writer, http.StatusInternalServerError, codeInternal, "サーバーの内部でエラーが起きました")
	}
}
