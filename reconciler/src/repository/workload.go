package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// workloadView は、reconciler が読む workloads の列と、結合した tenants と specs の列。書き込みには使わない
// (TableName を持たないので、読むときに Table で指す。reconciler は workloads の列を書かないため)。
// specs は LEFT JOIN なので、行が無いときの列は NULL になる。
type workloadView struct {
	ID                string     `gorm:"column:id"`
	TenantID          string     `gorm:"column:tenant_id"`
	Name              string     `gorm:"column:name"`
	Count             *int       `gorm:"column:count"`
	SpecVersion       int        `gorm:"column:spec_version"`
	RestartGeneration *int       `gorm:"column:restart_generation"`
	Generation        int64      `gorm:"column:generation"`
	DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
	TenantStatus      *string    `gorm:"column:tenant_status"`
	TenantDeleting    bool       `gorm:"column:tenant_deleting"`

	ImageDigest          *string    `gorm:"column:image_digest"`
	Command              []byte     `gorm:"column:command"`
	Args                 []byte     `gorm:"column:args"`
	Env                  []byte     `gorm:"column:env"`
	Files                []byte     `gorm:"column:files"`
	Ports                []byte     `gorm:"column:ports"`
	HealthCheck          []byte     `gorm:"column:health_check"`
	CPUMillis            *int       `gorm:"column:cpu_millis"`
	MemoryMiB            *int       `gorm:"column:memory_mib"`
	EphemeralStorageMiB  *int       `gorm:"column:ephemeral_storage_mib"`
	StopGraceSeconds     *int       `gorm:"column:stop_grace_seconds"`
	DeployTimeoutSeconds *int       `gorm:"column:deploy_timeout_seconds"`
	SpecCreatedAt        *time.Time `gorm:"column:spec_created_at"`
}

// workloadColumns は、workloadView に読む列。
const workloadColumns = "w.id, w.tenant_id, w.name, w.count, w.spec_version, w.restart_generation, w.generation, w.delete_requested_at, t.status AS tenant_status, " +
	"(t.delete_requested_at IS NOT NULL) AS tenant_deleting, s.image_digest, s.command, s.args, s.env, s.files, s.ports, s.health_check, " +
	"s.cpu_millis, s.memory_mib, s.ephemeral_storage_mib, s.stop_grace_seconds, s.deploy_timeout_seconds, s.created_at AS spec_created_at"

// WorkloadRepository は、反映するべき Workload を DB から読む。reconciler は workloads の列を書かない。
type WorkloadRepository struct {
	db *gorm.DB
}

// NewWorkloadRepository は WorkloadRepository を作る。
func NewWorkloadRepository(db *gorm.DB) *WorkloadRepository {
	return &WorkloadRepository{db: db}
}

// query は、workloads に Tenant と今の版の Spec を結合した問い合わせを返す。
// long_running だけを読む(job は段階 4)。
func (repo *WorkloadRepository) query(ctx context.Context) *gorm.DB {
	return repo.db.WithContext(ctx).Table("workloads AS w").
		Joins("JOIN tenants t ON t.id = w.tenant_id").
		Joins("LEFT JOIN specs s ON s.workload_id = w.id AND s.version = w.spec_version").
		Where("w.type = ?", string(sharedmodel.WorkloadTypeLongRunning))
}

// List は、すべての long_running の Workload を、作った順に返す。
func (repo *WorkloadRepository) List(ctx context.Context) ([]model.WorkloadRecord, error) {
	var views []workloadView
	if err := repo.query(ctx).Select(workloadColumns).Order("w.created_at, w.id").Find(&views).Error; err != nil {
		return nil, fmt.Errorf("workloads の読み込み: %w", err)
	}
	records := make([]model.WorkloadRecord, 0, len(views))
	for _, view := range views {
		records = append(records, view.record())
	}
	return records, nil
}

// Wanted は、Workload の行がまだあり、Workload も Tenant も削除を受け付けておらず、
// あるべき状態(generation)が、判断に使った行のままかを返す。
func (repo *WorkloadRepository) Wanted(ctx context.Context, id sharedmodel.WorkloadID, generation int64) (bool, error) {
	var count int64
	err := repo.query(ctx).Where("w.id = ? AND w.generation = ? AND w.delete_requested_at IS NULL AND t.delete_requested_at IS NULL", id.String(), generation).Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("workloads の確認: %w", err)
	}
	return count > 0, nil
}

// record は、読んだ行を model の値にする。Spec の行が無いか、読めなければ Spec は nil のまま(読めない理由は SpecError に入る)。
func (view workloadView) record() model.WorkloadRecord {
	record := model.WorkloadRecord{
		ID: sharedmodel.WorkloadID(view.ID), TenantID: sharedmodel.TenantID(view.TenantID), Name: view.Name,
		SpecVersion: view.SpecVersion, Generation: view.Generation, DeleteRequested: view.DeleteRequestedAt != nil,
		TenantReady:    view.TenantStatus != nil && *view.TenantStatus == sharedmodel.TenantStatusReady,
		TenantDeleting: view.TenantDeleting,
	}
	if view.Count != nil {
		record.Count = *view.Count
	}
	if view.RestartGeneration != nil {
		record.RestartGen = *view.RestartGeneration
	}
	if view.ImageDigest == nil || view.CPUMillis == nil || view.MemoryMiB == nil || view.EphemeralStorageMiB == nil ||
		view.StopGraceSeconds == nil || view.DeployTimeoutSeconds == nil || view.SpecCreatedAt == nil {
		return record
	}
	spec := &model.SpecRecord{
		ImageDigest: *view.ImageDigest, CPUMillis: *view.CPUMillis, MemoryMiB: *view.MemoryMiB, EphemeralStorageMiB: *view.EphemeralStorageMiB,
		StopGraceSeconds: *view.StopGraceSeconds, DeployTimeoutSeconds: *view.DeployTimeoutSeconds,
		CreatedAt: *view.SpecCreatedAt,
	}
	targets := []struct {
		name   string
		raw    []byte
		target any
	}{
		{"command", view.Command, &spec.Command}, {"args", view.Args, &spec.Args},
		{"env", view.Env, &spec.Env}, {"files", view.Files, &spec.Files}, {"ports", view.Ports, &spec.Ports},
		{"health_check", view.HealthCheck, &spec.HealthCheck},
	}
	for _, item := range targets {
		if len(item.raw) == 0 {
			continue
		}
		// 1つの Workload の Spec が壊れていても、一覧全体を失敗にせず、その Workload の反映だけを失敗にする。
		// エラーの文には、項目の名前だけを書く(json のエラーは値を含まない)
		if err := json.Unmarshal(item.raw, item.target); err != nil {
			record.SpecError = fmt.Errorf("specs の %s を読めません: %w", item.name, err)
			return record
		}
	}
	record.Spec = spec
	return record
}
