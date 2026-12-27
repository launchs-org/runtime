package web

import (
	"fmt"
	"net/http"

	"github.com/launchs-org/runner/base/rule"
)

// エラーの code。PaaS が判断に使う、変わらない文字列(runner/docs/openapi.yaml の Error)。
const (
	CodeInvalidRequest       = "invalid_request"
	CodeUnsupportedMediaType = "unsupported_media_type"
	CodeUnauthorized         = "unauthorized"
	CodeForbidden            = "forbidden"
	CodeNotFound             = "not_found"
	CodeDeleting             = "deleting"
	CodeInternal             = "internal_error"
	CodeDatabaseUnavailable  = "database_unavailable"
	CodeClusterUnavailable   = "cluster_unavailable"
	CodeNameTaken            = "name_taken"
	CodeQuotaExceeded        = "quota_exceeded"
	CodeNotSupportedForJob   = "not_supported_for_job"
	CodeSpecTooLarge         = "spec_too_large"
	CodeImageNotFound        = "image_not_found"
	CodeRegistryUnavailable  = "registry_unavailable"
	CodeRateLimited          = "rate_limited"
	CodeVolumeResizing       = "volume_resizing"
	CodeVolumeInUse          = "volume_in_use"
	CodeVolumeNotFound       = "volume_not_found"
	CodeDedicatedVolumeCount = "dedicated_volume_count"
	CodeHostTaken            = "host_taken"
	CodeRouteConflict        = "route_conflict"
	CodeRouteTargetIsJob     = "route_target_not_long_running"
	CodeRouteTargetsWorkload = "route_targets_workload"
	CodePortUsedByRoute      = "port_used_by_route"
	CodePipelineStep         = "pipeline_step"
)

// ErrorBody はエラーの応答の形 {error: {code, message, details}}。
type ErrorBody struct {
	Error ErrorContent `json:"error"`
}

// ErrorContent はエラーの応答の中身。code は PaaS が判断に使う変わらない文字列。
type ErrorContent struct {
	Code    string        `json:"code"`
	Message string        `json:"message"`
	Details []FieldDetail `json:"details,omitempty"`
}

// FieldDetail は入力の不正(400)のときの、項目ごとの理由。
type FieldDetail struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// maxDetails は、400 の details に載せる項目の数の上限。
// 本文の大きさは 2MiB まで許すので、不正な項目が何万個もあると、応答も何万行になるため。
const maxDetails = 100

// LimitDetails は、入力の不正を details の形にする。maxDetails を超えた分は切り、切ったことを最後の項目で知らせる。
func LimitDetails(problems []rule.FieldProblem) []FieldDetail {
	shown := problems
	if len(shown) > maxDetails {
		shown = shown[:maxDetails]
	}
	details := make([]FieldDetail, 0, len(shown)+1)
	for _, problem := range shown {
		details = append(details, FieldDetail{Field: problem.Field, Message: problem.Message})
	}
	if len(problems) > maxDetails {
		details = append(details, FieldDetail{Field: "", Message: fmt.Sprintf("ほかにも %d 件の不正があります", len(problems)-maxDetails)})
	}
	return details
}

// WriteError はエラーを決まった形で返す。message は人が読むための説明。
func WriteError(writer http.ResponseWriter, status int, code, message string, details ...FieldDetail) {
	WriteJSON(writer, status, ErrorBody{Error: ErrorContent{Code: code, Message: message, Details: details}})
}
