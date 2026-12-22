package controller

import (
	"fmt"
	"net/http"

	"github.com/launchs-org/runner/model"
)

// エラーの code。PaaS が判断に使う、変わらない文字列(runner/docs/openapi.yaml の Error)。
const (
	codeInvalidRequest       = "invalid_request"
	codeUnsupportedMediaType = "unsupported_media_type"
	codeUnauthorized         = "unauthorized"
	codeForbidden            = "forbidden"
	codeNotFound             = "not_found"
	codeDeleting             = "deleting"
	codeInternal             = "internal_error"
	codeDatabaseUnavailable  = "database_unavailable"
	codeClusterUnavailable   = "cluster_unavailable"
	codeNameTaken            = "name_taken"
	codeQuotaExceeded        = "quota_exceeded"
	codeNotSupportedForJob   = "not_supported_for_job"
	codeSpecTooLarge         = "spec_too_large"
	codeImageNotFound        = "image_not_found"
	codeRegistryUnavailable  = "registry_unavailable"
	codeRateLimited          = "rate_limited"
	codeVolumeResizing       = "volume_resizing"
	codeVolumeInUse          = "volume_in_use"
	codeVolumeNotFound       = "volume_not_found"
	codeDedicatedVolumeCount = "dedicated_volume_count"
	codeHostTaken            = "host_taken"
	codeRouteConflict        = "route_conflict"
	codeRouteTargetIsJob     = "route_target_not_long_running"
	codeRouteTargetsWorkload = "route_targets_workload"
	codePortUsedByRoute      = "port_used_by_route"
)

// errorBody はエラーの応答の形 {error: {code, message, details}}。
type errorBody struct {
	Error errorContent `json:"error"`
}

// errorContent はエラーの応答の中身。code は PaaS が判断に使う変わらない文字列。
type errorContent struct {
	Code    string        `json:"code"`
	Message string        `json:"message"`
	Details []fieldDetail `json:"details,omitempty"`
}

// fieldDetail は入力の不正(400)のときの、項目ごとの理由。
type fieldDetail struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// maxDetails は、400 の details に載せる項目の数の上限。
// 本文の大きさは 2MiB まで許すので、不正な項目が何万個もあると、応答も何万行になるため。
const maxDetails = 100

// limitDetails は、入力の不正を details の形にする。maxDetails を超えた分は切り、切ったことを最後の項目で知らせる。
func limitDetails(problems []model.FieldProblem) []fieldDetail {
	shown := problems
	if len(shown) > maxDetails {
		shown = shown[:maxDetails]
	}
	details := make([]fieldDetail, 0, len(shown)+1)
	for _, problem := range shown {
		details = append(details, fieldDetail{Field: problem.Field, Message: problem.Message})
	}
	if len(problems) > maxDetails {
		details = append(details, fieldDetail{Field: "", Message: fmt.Sprintf("ほかにも %d 件の不正があります", len(problems)-maxDetails)})
	}
	return details
}

// writeError はエラーを決まった形で返す。message は人が読むための説明。
func writeError(writer http.ResponseWriter, status int, code, message string, details ...fieldDetail) {
	writeJSON(writer, status, errorBody{Error: errorContent{Code: code, Message: message, Details: details}})
}
