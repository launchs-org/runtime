package repository

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// workloadRow は、workloads の行のうち、runner が書く列(dev-docs/database.md)。
// watcher の列(status、reasons、observed_spec_version、observed_generation、ready_count、unready_since、exit_code、output、finished_at)は持たない。
// 持つと、保存のたびに watcher の書いた値を上書きしてしまうため。
type workloadRow struct {
	ID                 string     `gorm:"column:id;primaryKey"`
	TenantID           string     `gorm:"column:tenant_id"`
	Name               string     `gorm:"column:name"`
	Type               string     `gorm:"column:type"`
	Count              *int       `gorm:"column:count"`
	SpecVersion        int        `gorm:"column:spec_version"`
	RestartGeneration  *int       `gorm:"column:restart_generation"`
	Generation         int64      `gorm:"column:generation"`
	SupersededVersions []int      `gorm:"column:superseded_versions;serializer:json"`
	DeleteRequestedAt  *time.Time `gorm:"column:delete_requested_at"`
	CreatedAt          time.Time  `gorm:"column:created_at"`
	UpdatedAt          time.Time  `gorm:"column:updated_at"`
	PipelineID         *string    `gorm:"column:pipeline_id"`
	StepIndex          *int       `gorm:"column:step_index"`
}

// TableName は GORM に、この構造体が workloads テーブルの行であることを伝える。
func (workloadRow) TableName() string { return "workloads" }

// workloadView は、API で返すために読む行。watcher が書く列と、他の表から補う値も読む。
// 書き込みには使わない(TableName を持たないので、読むときに Table で指す)。
type workloadView struct {
	ID                  string     `gorm:"column:id"`
	TenantID            string     `gorm:"column:tenant_id"`
	Name                string     `gorm:"column:name"`
	Type                string     `gorm:"column:type"`
	Count               *int       `gorm:"column:count"`
	SpecVersion         int        `gorm:"column:spec_version"`
	RestartGeneration   *int       `gorm:"column:restart_generation"`
	Generation          int64      `gorm:"column:generation"`
	DeleteRequestedAt   *time.Time `gorm:"column:delete_requested_at"`
	SupersededVersions  []int      `gorm:"column:superseded_versions;serializer:json"`
	SettledGeneration   *int64     `gorm:"column:settled_generation"`
	Status              *string    `gorm:"column:status"`
	Reasons             []byte     `gorm:"column:reasons"`
	ObservedSpecVersion *int       `gorm:"column:observed_spec_version"`
	ReadyCount          *int       `gorm:"column:ready_count"`
	ObservedGeneration  *int64     `gorm:"column:observed_generation"`
	ExitCode            *int       `gorm:"column:exit_code"`
	Output              *string    `gorm:"column:output"`
	FinishedAt          *time.Time `gorm:"column:finished_at"`
	CreatedAt           time.Time  `gorm:"column:created_at"`
	UpdatedAt           time.Time  `gorm:"column:updated_at"`
	PipelineID          *string    `gorm:"column:pipeline_id"`
	StepIndex           *int       `gorm:"column:step_index"`
	TenantDeleting      bool       `gorm:"column:tenant_deleting"`
	HasPorts            bool       `gorm:"column:has_ports"`
}

// workloadsTable は、読むときに指すテーブルの名前(別名 w を付ける)。
const workloadsTable = "workloads AS w"

// workloadColumns は、workloadView に読む列。Tenant の削除中かと、今の版にポートがあるかは、結合した表から求める。
const workloadColumns = "w.id, w.tenant_id, w.name, w.type, w.count, w.spec_version, w.restart_generation, w.generation, w.superseded_versions, w.settled_generation, w.delete_requested_at, " +
	"w.pipeline_id, w.step_index, w.status, w.reasons, w.observed_spec_version, w.ready_count, w.observed_generation, w.exit_code, w.output, w.finished_at, w.created_at, w.updated_at, " +
	"(t.delete_requested_at IS NOT NULL) AS tenant_deleting, (COALESCE(jsonb_array_length(s.ports), 0) > 0) AS has_ports"

// record は、読んだ行を model の値に戻す。
func (view workloadView) record() (model.WorkloadRecord, error) {
	reasons := []model.Reason{}
	if len(view.Reasons) > 0 {
		if err := json.Unmarshal(view.Reasons, &reasons); err != nil {
			return model.WorkloadRecord{}, fmt.Errorf("workloads の reasons を読めません: %w", err)
		}
	}
	var pipelineID *sharedmodel.PipelineID
	if view.PipelineID != nil {
		id := sharedmodel.PipelineID(*view.PipelineID)
		pipelineID = &id
	}
	return model.WorkloadRecord{
		PipelineID: pipelineID, StepIndex: view.StepIndex,
		ID: sharedmodel.WorkloadID(view.ID), TenantID: sharedmodel.TenantID(view.TenantID), Name: view.Name,
		Type: sharedmodel.WorkloadType(view.Type), Count: view.Count, SpecVersion: view.SpecVersion,
		RestartGeneration: view.RestartGeneration, Generation: view.Generation, DeleteRequestedAt: table.UTCPointer(view.DeleteRequestedAt),
		CreatedAt: view.CreatedAt.UTC(), UpdatedAt: view.UpdatedAt.UTC(),
		SupersededVersions: view.SupersededVersions, SettledGeneration: view.SettledGeneration,
		Status: view.Status, Reasons: reasons, ObservedSpecVersion: view.ObservedSpecVersion, ReadyCount: view.ReadyCount, ObservedGeneration: view.ObservedGeneration,
		ExitCode: view.ExitCode, Output: view.Output, FinishedAt: table.UTCPointer(view.FinishedAt),
		TenantDeleting: view.TenantDeleting, HasPorts: view.HasPorts,
	}, nil
}

// newWorkloadRow は、model の Workload から、書く行を作る。
func newWorkloadRow(workload model.Workload) workloadRow {
	record := workload.Record()
	// nil は JSON の null になるので、空の配列にする
	superseded := append([]int{}, record.SupersededVersions...)
	var pipelineID *string
	if record.PipelineID != nil {
		id := record.PipelineID.String()
		pipelineID = &id
	}
	return workloadRow{
		PipelineID: pipelineID, StepIndex: record.StepIndex,
		SupersededVersions: superseded,
		ID:                 record.ID.String(), TenantID: record.TenantID.String(), Name: record.Name, Type: string(record.Type),
		Count: record.Count, SpecVersion: record.SpecVersion, RestartGeneration: record.RestartGeneration, Generation: record.Generation,
		DeleteRequestedAt: record.DeleteRequestedAt, CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
	}
}
