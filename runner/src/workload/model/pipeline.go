package model

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// PipelineStatus は、API で返すパイプラインの状態。
type PipelineStatus string

// PipelineStatus の値。
const (
	PipelineRunning   PipelineStatus = sharedmodel.PipelineStatusRunning
	PipelineSucceeded PipelineStatus = sharedmodel.PipelineStatusSucceeded
	PipelineFailed    PipelineStatus = sharedmodel.PipelineStatusFailed
	PipelineDeleting  PipelineStatus = "deleting"
)

// NewPipelineID は、新しいパイプラインの ID(UUID v7)を発行する。
func NewPipelineID() (sharedmodel.PipelineID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("UUID v7 の作成: %w", err)
	}
	return sharedmodel.PipelineID(id.String()), nil
}

// ParsePipelineID は、文字列をパイプラインの ID として読む。UUID でなければ、あり得ない ID なので ErrPipelineNotFound。
func ParsePipelineID(raw string) (sharedmodel.PipelineID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return "", ErrPipelineNotFound
	}
	return sharedmodel.PipelineID(id.String()), nil
}

// PipelineRecord は、DB の1行とパイプラインを行き来するための値。watcher が書く列は、読むだけ。
type PipelineRecord struct {
	ID                sharedmodel.PipelineID
	TenantID          sharedmodel.TenantID
	Name              string
	TimeoutSeconds    int
	Workspace         *Workspace
	DeleteRequestedAt *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time

	Status     *string
	Reason     *string
	FinishedAt *time.Time

	TenantDeleting bool // Tenant が削除中か(Tenant の表から補う値)
}

// Pipeline は、job を順番に実行する 1 回分。Steps は、実行順の step の Workload。
type Pipeline struct {
	record PipelineRecord
	steps  []Workload
}

// NewPipeline は、受け付けたパイプラインと、その step の Workload を作る。
// stepIDs は、step と同じ順で、同じ数だけ渡す。時刻は DB の精度(マイクロ秒)にそろえる。
func NewPipeline(tenantID sharedmodel.TenantID, request PipelineRequest, stepIDs []sharedmodel.WorkloadID, now time.Time) Pipeline {
	stamp := now.UTC().Truncate(time.Microsecond)
	id := request.ID()
	pipeline := Pipeline{record: PipelineRecord{
		ID: id, TenantID: tenantID, Name: request.Name().String(), TimeoutSeconds: request.timeoutSeconds,
		Workspace: request.Workspace(), CreatedAt: stamp, UpdatedAt: stamp,
	}}
	for index, step := range request.Steps() {
		workload := NewWorkload(stepIDs[index], tenantID, step, now)
		position := index
		workload.record.PipelineID, workload.record.StepIndex = &id, &position
		pipeline.steps = append(pipeline.steps, workload)
	}
	return pipeline
}

// RestorePipeline は、DB から読んだ行と step を、パイプラインに戻す。
func RestorePipeline(record PipelineRecord, steps []Workload) Pipeline {
	return Pipeline{record: record, steps: steps}
}

// Record は、DB に書くための値を返す。
func (pipeline Pipeline) Record() PipelineRecord { return pipeline.record }

// Steps は、実行順の step の Workload を返す。
func (pipeline Pipeline) Steps() []Workload { return pipeline.steps }

// StepName は、step の name(Workload の name から、パイプラインの name を除いたもの)を返す。
func (pipeline Pipeline) StepName(step Workload) string {
	return strings.TrimPrefix(step.Name(), pipeline.record.Name+"-")
}

// Status は、API で返す状態を決める。削除の受け付けか Tenant の削除があれば deleting。
// 次に watcher が書いた終わりの状態。まだ無ければ running。
func (pipeline Pipeline) Status() PipelineStatus {
	switch {
	case pipeline.record.DeleteRequestedAt != nil || pipeline.record.TenantDeleting:
		return PipelineDeleting
	case pipeline.record.Status != nil:
		return PipelineStatus(*pipeline.record.Status)
	default:
		return PipelineRunning
	}
}

// Cursor は、このパイプラインを最後に返した一覧の続きの位置を返す。
func (pipeline Pipeline) Cursor() PipelineCursor {
	return PipelineCursor{CreatedAt: pipeline.record.CreatedAt, ID: pipeline.record.ID}
}

// RequestDelete は、削除を受け付けた印を付ける。削除中にもう一度呼ばれても、最初の時刻を残す。
func (pipeline *Pipeline) RequestDelete(now time.Time) {
	if pipeline.record.DeleteRequestedAt != nil {
		return
	}
	stamp := now.UTC().Truncate(time.Microsecond)
	pipeline.record.DeleteRequestedAt = &stamp
	pipeline.record.UpdatedAt = stamp
}

// PipelineCursor は、パイプラインの一覧の続きの位置。作った順(created_at、id)の、最後に返した行。
type PipelineCursor struct {
	CreatedAt time.Time
	ID        sharedmodel.PipelineID
}

// Encode は、中身を見せない文字列にする。
func (cursor PipelineCursor) Encode() string {
	return rule.EncodeCursor(cursor.CreatedAt, cursor.ID.String())
}

// DecodePipelineCursor は、Encode した文字列を元に戻す。壊れていれば rule.ErrInvalidCursor。
func DecodePipelineCursor(encoded string) (PipelineCursor, error) {
	createdAt, raw, err := rule.DecodeCursor(encoded)
	if err != nil {
		return PipelineCursor{}, err
	}
	id, err := ParsePipelineID(raw)
	if err != nil {
		return PipelineCursor{}, rule.ErrInvalidCursor
	}
	return PipelineCursor{CreatedAt: createdAt, ID: id}, nil
}

// PipelinePage は、パイプラインの一覧の1ページ分。
type PipelinePage struct {
	Items      []Pipeline
	NextCursor string // 次のページを取るときに渡す。最後なら空
}
