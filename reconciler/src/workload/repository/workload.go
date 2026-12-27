// Package repository は、Workload(job、鍵、古い版の片付けを含む) について reconciler が読み書きする DB の操作を持つ。
package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// workloadView は、reconciler が読む workloads の列と、結合した tenants と specs の列。書き込みには使わない
// (TableName を持たないので、読むときに Table で指す。書く列は、下の WorkloadRepository の説明にある、決まったものだけ)。
// specs は LEFT JOIN なので、行が無いときの列は NULL になる。
type workloadView struct {
	ID                string     `gorm:"column:id"`
	TenantID          string     `gorm:"column:tenant_id"`
	Name              string     `gorm:"column:name"`
	Count             *int       `gorm:"column:count"`
	SpecVersion       int        `gorm:"column:spec_version"`
	RestartGeneration *int       `gorm:"column:restart_generation"`
	Generation        int64      `gorm:"column:generation"`
	Settled           bool       `gorm:"column:settled"`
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
	HasPermissions       bool       `gorm:"column:has_permissions"`
	ImagePullAuth        []byte     `gorm:"column:image_pull_auth"`
	CPUMillis            *int       `gorm:"column:cpu_millis"`
	MemoryMiB            *int       `gorm:"column:memory_mib"`
	EphemeralStorageMiB  *int       `gorm:"column:ephemeral_storage_mib"`
	StopGraceSeconds     *int       `gorm:"column:stop_grace_seconds"`
	DeployTimeoutSeconds *int       `gorm:"column:deploy_timeout_seconds"`
	Profile              *string    `gorm:"column:profile"`
	Retries              *int       `gorm:"column:retries"`
	TimeoutSeconds       *int       `gorm:"column:timeout_seconds"`
	JobStartedAt         *time.Time `gorm:"column:job_started_at"`
	Mounts               []byte     `gorm:"column:mounts"`
	FinishedAt           *time.Time `gorm:"column:finished_at"`
	SpecCreatedAt        *time.Time `gorm:"column:spec_created_at"`
}

// mountsColumn は、今の版の mounts(JSON)。指している Volume が共有かも一緒に読む。
// Volume の行が無ければ専有とみなす(更新を Recreate にする安全な側)。
const mountsColumn = `(SELECT COALESCE(json_agg(json_build_object('volume', m.volume_name, 'path', m.path, 'read_only', m.read_only,
	'shared', COALESCE(vol.shared, false)) ORDER BY m.path), '[]') FROM spec_mounts m
	LEFT JOIN volumes vol ON vol.tenant_id = w.tenant_id AND vol.name = m.volume_name
	WHERE m.workload_id = w.id AND m.version = w.spec_version) AS mounts`

// workloadColumns は、workloadView に読む列。
const workloadColumns = "w.id, w.tenant_id, w.name, w.count, w.spec_version, w.restart_generation, w.generation, COALESCE(w.settled_generation = w.generation, false) AS settled, w.delete_requested_at, t.status AS tenant_status, " +
	"(t.delete_requested_at IS NOT NULL) AS tenant_deleting, s.image_digest, s.command, s.args, s.env, s.files, s.ports, s.health_check, (s.api_permissions IS NOT NULL) AS has_permissions, s.profile, s.image_pull_auth, " +
	"s.cpu_millis, s.memory_mib, s.ephemeral_storage_mib, s.stop_grace_seconds, s.deploy_timeout_seconds, s.retries, s.timeout_seconds, w.job_started_at, w.finished_at, s.created_at AS spec_created_at, " + mountsColumn

// WorkloadRepository は、反映するべき Workload を DB から読む。workloads の列で書くのは、job を始めた時刻(job.go の MarkJobStarted)だけ。
// ほかに、作り方の移行の失敗だけは ManifestMigrationRepository が status と reasons に書く(dev-docs/database.md)。
type WorkloadRepository struct {
	db *gorm.DB
}

// NewWorkloadRepository は WorkloadRepository を作る。
func NewWorkloadRepository(db *gorm.DB) *WorkloadRepository {
	return &WorkloadRepository{db: db}
}

// query は、workloads に Tenant と今の版の Spec を結合した問い合わせを、種類を絞って返す。
func (repo *WorkloadRepository) query(ctx context.Context, kind sharedmodel.WorkloadType) *gorm.DB {
	return repo.db.WithContext(ctx).Table("workloads AS w").
		Joins("JOIN tenants t ON t.id = w.tenant_id").
		Joins("LEFT JOIN specs s ON s.workload_id = w.id AND s.version = w.spec_version").
		Where("w.type = ?", string(kind))
}

// List は、すべての long_running の Workload を、作った順に返す。
func (repo *WorkloadRepository) List(ctx context.Context) ([]model.WorkloadRecord, error) {
	var views []workloadView
	if err := repo.query(ctx, sharedmodel.WorkloadTypeLongRunning).Select(workloadColumns).Order("w.created_at, w.id").Find(&views).Error; err != nil {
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
	err := repo.query(ctx, sharedmodel.WorkloadTypeLongRunning).Where("w.id = ? AND w.generation = ? AND w.delete_requested_at IS NULL AND t.delete_requested_at IS NULL", id.String(), generation).Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("workloads の確認: %w", err)
	}
	return count > 0, nil
}

// record は、読んだ行を model の値にする。Spec の行が無いか、読めなければ Spec は nil のまま(読めない理由は SpecError に入る)。
func (view workloadView) record() model.WorkloadRecord {
	record := model.WorkloadRecord{
		ID: sharedmodel.WorkloadID(view.ID), TenantID: sharedmodel.TenantID(view.TenantID), Name: view.Name,
		SpecVersion: view.SpecVersion, Generation: view.Generation, Settled: view.Settled, DeleteRequested: view.DeleteRequestedAt != nil,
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
		view.StopGraceSeconds == nil || view.SpecCreatedAt == nil || !view.hasTypeColumns() {
		return record
	}
	spec := &model.SpecRecord{
		ImageDigest: *view.ImageDigest, CPUMillis: *view.CPUMillis, MemoryMiB: *view.MemoryMiB, EphemeralStorageMiB: *view.EphemeralStorageMiB,
		StopGraceSeconds: *view.StopGraceSeconds, DeployTimeoutSeconds: intValue(view.DeployTimeoutSeconds),
		Retries: intValue(view.Retries), TimeoutSeconds: intValue(view.TimeoutSeconds),
		Profile:   profileValue(view.Profile),
		CreatedAt: *view.SpecCreatedAt, HasPermissions: view.HasPermissions,
	}
	targets := []struct {
		name   string
		raw    []byte
		target any
	}{
		{"command", view.Command, &spec.Command}, {"args", view.Args, &spec.Args},
		{"env", view.Env, &spec.Env}, {"files", view.Files, &spec.Files}, {"ports", view.Ports, &spec.Ports},
		{"health_check", view.HealthCheck, &spec.HealthCheck},
		{"mounts", view.Mounts, &spec.Mounts},
		{"image_pull_auth", view.ImagePullAuth, &spec.ImagePullAuth},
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

// hasTypeColumns は、種類ごとの必須の列があるかを返す。long_running は deploy_timeout_seconds、job は retries と timeout_seconds。
func (view workloadView) hasTypeColumns() bool {
	return view.DeployTimeoutSeconds != nil || (view.Retries != nil && view.TimeoutSeconds != nil)
}

// intValue は、NULL を 0 にする。
func intValue(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

// profileValue は、NULL(指定なし)を空の値にする。
func profileValue(value *string) sharedmodel.Profile {
	if value == nil {
		return sharedmodel.ProfileNone
	}
	return sharedmodel.Profile(*value)
}
