package model

// PipelineID はパイプラインの ID(UUID v7)。runner が発行する。
type PipelineID string

// String は ID の文字列を返す。
func (id PipelineID) String() string {
	return string(id)
}

// パイプラインの status。running は DB では NULL で、終わったものだけを watcher が書く。削除中は delete_requested_at で表す。
const (
	// PipelineStatusRunning は、終わっていない。
	PipelineStatusRunning = "running"
	// PipelineStatusSucceeded は、全部の step が成功した。
	PipelineStatusSucceeded = "succeeded"
	// PipelineStatusFailed は、どれかの step が失敗したか、全体の制限時間を超えた。
	PipelineStatusFailed = "failed"
)

// パイプラインが failed になった理由(pipelines.reason。watcher が書く)。
const (
	// PipelineReasonStepFailed は、step が失敗した。
	PipelineReasonStepFailed = "step_failed"
	// PipelineReasonTimeout は、全体の制限時間を超えた。
	PipelineReasonTimeout = "timeout"
)
