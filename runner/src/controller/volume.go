package controller

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// VolumeService は、controller が必要とする Volume の手順(service.VolumeService が満たす)。
type VolumeService interface {
	Create(ctx context.Context, tenantID sharedmodel.TenantID, input model.VolumeInput) (model.Volume, error)
	Get(ctx context.Context, id sharedmodel.VolumeID) (model.Volume, error)
	List(ctx context.Context, tenantID sharedmodel.TenantID, limit int, cursor string) (model.VolumePage, error)
	Resize(ctx context.Context, id sharedmodel.VolumeID, size *int) (model.Volume, error)
	Delete(ctx context.Context, id sharedmodel.VolumeID) (model.Volume, error)
}

// VolumeController は Volume の API を担当する。
type VolumeController struct {
	volumes VolumeService
}

// NewVolumeController は VolumeController を作る。
func NewVolumeController(volumes VolumeService) *VolumeController {
	return &VolumeController{volumes: volumes}
}

// createVolumeRequest は Volume の作成の本文。
type createVolumeRequest struct {
	Name    string `json:"name"`
	SizeGiB *int   `json:"size_gib"`
	Shared  bool   `json:"shared"`
}

// resizeVolumeRequest は容量の変更の本文。
type resizeVolumeRequest struct {
	SizeGiB *int `json:"size_gib"`
}

// volumeResponse は Volume の応答(runner/docs/openapi.yaml の Volume)。
type volumeResponse struct {
	ID        string   `json:"id"`
	TenantID  string   `json:"tenant_id"`
	Name      string   `json:"name"`
	SizeGiB   int      `json:"size_gib"`
	Shared    bool     `json:"shared"`
	Status    string   `json:"status"`
	Reason    *string  `json:"reason"`
	CreatedAt string   `json:"created_at"`
	MountedBy []string `json:"mounted_by"`
}

// newVolumeResponse は Volume を応答の形にする。
func newVolumeResponse(volume model.Volume) volumeResponse {
	record := volume.Record()
	mountedBy := append([]string{}, record.MountedBy...)
	return volumeResponse{
		MountedBy: mountedBy,
		ID:        record.ID.String(), TenantID: record.TenantID.String(), Name: record.Name, SizeGiB: record.SizeGiB, Shared: record.Shared,
		Status: string(volume.Status()), Reason: volume.Reason(), CreatedAt: record.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
}

// create は POST /api/v1/tenants/{tenant_id}/volumes。
func (ctrl *VolumeController) create(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := tenantIDFrom(writer, request)
	if !ok {
		return
	}
	var body createVolumeRequest
	if failure := decodeJSON(writer, request, &body); failure != nil {
		failure.write(writer)
		return
	}
	volume, err := ctrl.volumes.Create(request.Context(), tenantID, model.VolumeInput{Name: body.Name, SizeGiB: body.SizeGiB, Shared: body.Shared})
	respondVolume(writer, request, http.StatusAccepted, volume, err)
}

// get は GET /api/v1/volumes/{volume_id}。
func (ctrl *VolumeController) get(writer http.ResponseWriter, request *http.Request) {
	id, ok := volumeIDFrom(writer, request)
	if !ok {
		return
	}
	volume, err := ctrl.volumes.Get(request.Context(), id)
	respondVolume(writer, request, http.StatusOK, volume, err)
}

// list は GET /api/v1/tenants/{tenant_id}/volumes。
func (ctrl *VolumeController) list(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := tenantIDFrom(writer, request)
	if !ok {
		return
	}
	limit, ok := listLimit(writer, request, defaultListLimit, maxListLimit)
	if !ok {
		return
	}
	page, err := ctrl.volumes.List(request.Context(), tenantID, limit, request.URL.Query().Get("cursor"))
	if err != nil {
		writeVolumeError(request.Context(), writer, err)
		return
	}
	items := make([]volumeResponse, 0, len(page.Items))
	for _, volume := range page.Items {
		items = append(items, newVolumeResponse(volume))
	}
	writeJSON(writer, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor(page.NextCursor)})
}

// resize は PATCH /api/v1/volumes/{volume_id}。
func (ctrl *VolumeController) resize(writer http.ResponseWriter, request *http.Request) {
	id, ok := volumeIDFrom(writer, request)
	if !ok {
		return
	}
	var body resizeVolumeRequest
	if failure := decodeJSON(writer, request, &body); failure != nil {
		failure.write(writer)
		return
	}
	volume, err := ctrl.volumes.Resize(request.Context(), id, body.SizeGiB)
	respondVolume(writer, request, http.StatusAccepted, volume, err)
}

// remove は DELETE /api/v1/volumes/{volume_id}。
func (ctrl *VolumeController) remove(writer http.ResponseWriter, request *http.Request) {
	id, ok := volumeIDFrom(writer, request)
	if !ok {
		return
	}
	volume, err := ctrl.volumes.Delete(request.Context(), id)
	respondVolume(writer, request, http.StatusAccepted, volume, err)
}

// respondVolume は、手順の結果を、Volume かエラーの応答にする。
func respondVolume(writer http.ResponseWriter, request *http.Request, status int, volume model.Volume, err error) {
	if err != nil {
		writeVolumeError(request.Context(), writer, err)
		return
	}
	writeJSON(writer, status, newVolumeResponse(volume))
}

// volumeIDFrom は、パスの volume_id を読む。
func volumeIDFrom(writer http.ResponseWriter, request *http.Request) (sharedmodel.VolumeID, bool) {
	id, err := model.ParseVolumeID(request.PathValue("volume_id"))
	if err != nil {
		writeVolumeError(request.Context(), writer, err)
		return "", false
	}
	return id, true
}

// writeVolumeError は、Volume に関わるエラーを HTTP の番号とエラーの形にする。それ以外は writeTenantError に任せる。
func writeVolumeError(ctx context.Context, writer http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, model.ErrVolumeInUse):
		writeError(writer, http.StatusConflict, codeVolumeInUse, "マウントしている Workload があるので削除できません")
	case errors.Is(err, model.ErrVolumeNotFound):
		writeError(writer, http.StatusNotFound, codeNotFound, "Volume が見つかりません")
	case errors.Is(err, model.ErrVolumeDeleting):
		writeError(writer, http.StatusConflict, codeDeleting, "Volume は削除中なので変えられません")
	case errors.Is(err, model.ErrVolumeNameTaken):
		writeError(writer, http.StatusConflict, codeNameTaken, "同じ name の Volume が Tenant の中にあります(削除中のものも含みます)")
	case errors.Is(err, model.ErrVolumeQuotaExceeded):
		writeError(writer, http.StatusConflict, codeQuotaExceeded, "Tenant の Volume の容量の合計が上限を超えます")
	case errors.Is(err, model.ErrVolumeResizing):
		writeError(writer, http.StatusConflict, codeVolumeResizing, "容量を増やしている途中です。終わってからやり直してください")
	default:
		writeTenantError(ctx, writer, err)
	}
}
