// Package repository は、Workload(job を含む) について watcher が読み書きする DB の操作を持つ。
package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/launchs-org/watcher/base/table"

	"gorm.io/gorm"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/workload/model"
)

// workloadsTable は、操作するテーブルの名前。
// 行の構造体(TableName を持つ型)を作らないのは、watcher が書く列の更新を、列を指定した Updates だけで行い、
// 他の列(runner の列)に触れる余地を無くすため。
const workloadsTable = "workloads"

// workloadView は、watcher が読む workloads の列と、Tenant が削除中かどうか。書き込みには使わない。
type workloadView struct {
	ID                  string     `gorm:"column:id"`
	TenantID            string     `gorm:"column:tenant_id"`
	Name                string     `gorm:"column:name"`
	Count               *int       `gorm:"column:count"`
	SpecVersion         int        `gorm:"column:spec_version"`
	Generation          int64      `gorm:"column:generation"`
	DeleteRequestedAt   *time.Time `gorm:"column:delete_requested_at"`
	Status              *string    `gorm:"column:status"`
	Reasons             []byte     `gorm:"column:reasons"`
	ObservedSpecVersion *int       `gorm:"column:observed_spec_version"`
	ObservedGeneration  *int64     `gorm:"column:observed_generation"`
	ReadyCount          *int       `gorm:"column:ready_count"`
	RestartGeneration   *int       `gorm:"column:restart_generation"`
	SettledGeneration   *int64     `gorm:"column:settled_generation"`
	UnreadySince        *time.Time `gorm:"column:unready_since"`
	DeployTimeout       *int       `gorm:"column:deploy_timeout_seconds"`
	HealthCheck         []byte     `gorm:"column:health_check"`
	Ports               []byte     `gorm:"column:ports"`
	TenantDeleting      bool       `gorm:"column:tenant_deleting"`
	TenantReady         bool       `gorm:"column:tenant_ready"`
}

// workloadColumns は、workloadView に読む列。
const workloadColumns = "w.id, w.tenant_id, w.name, w.count, w.spec_version, w.generation, w.delete_requested_at, w.status, w.reasons, " +
	"w.observed_spec_version, w.observed_generation, w.ready_count, w.restart_generation, w.settled_generation, w.unready_since, " +
	"s.deploy_timeout_seconds, s.health_check, s.ports, (t.delete_requested_at IS NOT NULL) AS tenant_deleting, COALESCE(t.status = 'ready', false) AS tenant_ready"

// WorkloadRepository は、Workload の状態の読み書き。
type WorkloadRepository struct {
	db *gorm.DB
}

// NewWorkloadRepository は WorkloadRepository を作る。
func NewWorkloadRepository(db *gorm.DB) *WorkloadRepository {
	return &WorkloadRepository{db: db}
}

// List は、DB にあるすべての long_running の Workload を作った順に返す(job は段階 4)。
// only があれば、その ID のものだけ。
func (repo *WorkloadRepository) List(ctx context.Context, only ...sharedmodel.WorkloadID) ([]model.Workload, error) {
	var views []workloadView
	err := repo.db.WithContext(ctx).Table(workloadsTable+" AS w").Select(workloadColumns).
		Joins("JOIN tenants t ON t.id = w.tenant_id").
		Joins("LEFT JOIN specs s ON s.workload_id = w.id AND s.version = w.spec_version").
		Where("w.type = ?", string(sharedmodel.WorkloadTypeLongRunning)).Scopes(table.OnlyIDs("w.id", only)).Order("w.created_at, w.id").Find(&views).Error
	if err != nil {
		return nil, fmt.Errorf("workloads の読み込み: %w", err)
	}
	workloads := make([]model.Workload, 0, len(views))
	for _, view := range views {
		workloads = append(workloads, view.workload())
	}
	return workloads, nil
}

// workload は、読んだ行を model の値にする。
// reasons が読めなければ空の配列として扱う(違えば、次の回で正しい値を書き直す)。
// health_check と ports が読めなければ、readiness が通らない理由を付けないだけにする(判断の他の部分は、止めない)。
func (view workloadView) workload() model.Workload {
	var reasons []model.Reason
	if err := json.Unmarshal(view.Reasons, &reasons); err != nil {
		reasons = nil
	}
	workload := model.Workload{
		ID: sharedmodel.WorkloadID(view.ID), TenantID: sharedmodel.TenantID(view.TenantID), Name: view.Name,
		SpecVersion: view.SpecVersion, Generation: view.Generation, DeleteRequested: view.DeleteRequestedAt != nil,
		TenantDeleting: view.TenantDeleting, TenantReady: view.TenantReady, Status: view.Status, Reasons: reasons,
		ObservedSpecVersion: view.ObservedSpecVersion, ObservedGeneration: view.ObservedGeneration, ReadyCount: view.ReadyCount,
		SettledGeneration: view.SettledGeneration, UnreadySince: view.UnreadySince, Readiness: view.readiness(),
	}
	if view.Count != nil {
		workload.Count = *view.Count
	}
	if view.RestartGeneration != nil {
		workload.RestartGeneration = *view.RestartGeneration
	}
	if view.DeployTimeout != nil {
		workload.DeployTimeoutSecs = *view.DeployTimeout
	}
	return workload
}

// readiness は、実際に使う readiness(省いたときの、ポートへの TCP 接続を含む)の、起動の遅れの判断に使う項目を返す。
func (view workloadView) readiness() *model.ReadinessCheck {
	var health *sharedmodel.HealthCheckRecord
	var ports []sharedmodel.PortRecord
	if len(view.HealthCheck) > 0 && json.Unmarshal(view.HealthCheck, &health) != nil {
		return nil
	}
	if len(view.Ports) > 0 && json.Unmarshal(view.Ports, &ports) != nil {
		return nil
	}
	probe := sharedmodel.EffectiveReadiness(health, ports)
	if probe == nil {
		return nil
	}
	return &model.ReadinessCheck{InitialDelaySeconds: probe.InitialDelaySeconds, PeriodSeconds: probe.PeriodSeconds, FailureThreshold: probe.FailureThreshold}
}

// UpdateState は、判断した状態を1回の更新で書く。runner の列(updated_at を含む)には触れない。
// status、reasons、ready_count、observed_spec_version、observed_generation、settled_generation、unready_since を1回の更新で書く
// (別々に書くと、途中で止まったときに、判断が半分だけ残るため)。
// observed_generation は、判断に使った行を読んだときの generation を、呼ぶ側が渡す(書くときに読み直した値は入れない)。
// すでにもっと新しい generation の判断が書かれていれば書かない(複数のリーダーが重なったとき、古い判断が新しい判断を上書きしないため)。
func (repo *WorkloadRepository) UpdateState(ctx context.Context, id sharedmodel.WorkloadID, state model.WorkloadState, event *model.WorkloadEvent) error {
	reasons, err := json.Marshal(append([]model.Reason{}, state.Reasons...))
	if err != nil {
		return fmt.Errorf("reasons の変換: %w", err)
	}
	return repo.updateWithEvent(ctx, id, event, func(tx *gorm.DB) *gorm.DB {
		return tx.Where("observed_generation IS NULL OR observed_generation <= ?", state.ObservedGeneration)
	}, map[string]any{
		"status": state.Status, "reasons": gorm.Expr("?::jsonb", string(reasons)), "ready_count": state.ReadyCount,
		"observed_spec_version": state.ObservedSpecVersion, "observed_generation": state.ObservedGeneration,
		"settled_generation": state.SettledGeneration, "unready_since": state.UnreadySince,
	})
}

// Delete は、消え終わった Workload の行を消す。specs は外部キーの CASCADE で一緒に消える。
// 削除を受け付けた行だけを消す(受け付けていない行を、誤って消さないため)。
// 向いている Route の行(削除中)が残っていれば、消さずに次の回に回す(外部キーがあり、消そうとすると失敗になるため)。
func (repo *WorkloadRepository) Delete(ctx context.Context, id sharedmodel.WorkloadID) error {
	err := repo.db.WithContext(ctx).Table(workloadsTable).
		Where("id = ? AND delete_requested_at IS NOT NULL AND NOT EXISTS (SELECT 1 FROM routes r WHERE r.workload_id = workloads.id)", id.String()).
		Delete(&workloadView{}).Error
	if err != nil {
		return fmt.Errorf("workloads の行の削除: %w", err)
	}
	return nil
}
