package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// pipelineNameConstraint は、Tenant の中で name を一意にする制約の名前(migrate/migration/00017_pipelines.sql)。
const pipelineNameConstraint = "pipelines_tenant_name_unique"

// pipelineRow は、pipelines の行のうち、runner が書く列(dev-docs/database.md)。watcher の列(status、reason、finished_at)は持たない。
type pipelineRow struct {
	ID                string     `gorm:"column:id;primaryKey"`
	TenantID          string     `gorm:"column:tenant_id"`
	Name              string     `gorm:"column:name"`
	TimeoutSeconds    int        `gorm:"column:timeout_seconds"`
	WorkspaceSizeGiB  *int       `gorm:"column:workspace_size_gib"`
	WorkspacePath     *string    `gorm:"column:workspace_path"`
	DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
	CreatedAt         time.Time  `gorm:"column:created_at"`
	UpdatedAt         time.Time  `gorm:"column:updated_at"`
}

// TableName は GORM に、この構造体が pipelines テーブルの行であることを伝える。
func (pipelineRow) TableName() string { return "pipelines" }

// workspaceVolumeRow は、workspace として作る volumes の行。runner が書く列だけ(dev-docs/database.md)。
type workspaceVolumeRow struct {
	ID         string    `gorm:"column:id;primaryKey"`
	TenantID   string    `gorm:"column:tenant_id"`
	Name       string    `gorm:"column:name"`
	SizeGiB    int       `gorm:"column:size_gib"`
	Shared     bool      `gorm:"column:shared"`
	PipelineID string    `gorm:"column:pipeline_id"`
	CreatedAt  time.Time `gorm:"column:created_at"`
	UpdatedAt  time.Time `gorm:"column:updated_at"`
}

// TableName は GORM に、この構造体が volumes テーブルの行であることを伝える。
func (workspaceVolumeRow) TableName() string { return "volumes" }

// Create は、1つのトランザクションの中で、Tenant を FOR UPDATE でロックし、上限と name を確かめてから、
// パイプライン、workspace の Volume、全部の step の Workload と Spec を保存する。1つでも通らなければ、何も作らない。
// ロックの順番は Tenant → Volume → Workload(dev-docs/database.md の「同時の要求の扱い」)。
// specs は、pipeline.Steps() と同じ順。
func (repo *PipelineRepository) Create(ctx context.Context, pipeline model.Pipeline, specs []model.SpecRecord) error {
	record := pipeline.Record()
	return repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		tenant, err := lockTenant(tx, record.TenantID, clause.LockingStrengthUpdate)
		if err != nil {
			return err
		}
		existing, err := countWorkloads(tx, record.TenantID)
		if err != nil {
			return err
		}
		if err := tenant.AdmitSteps(existing, len(pipeline.Steps())); err != nil {
			return err
		}
		if err := checkPipelineNames(tx, pipeline); err != nil {
			return err
		}
		if err := lockUserVolumes(tx, record.TenantID, specs); err != nil {
			return err
		}
		if err := insertPipeline(tx, record); err != nil {
			return err
		}
		if err := insertWorkspace(tx, tenant, record); err != nil {
			return err
		}
		for index, step := range pipeline.Steps() {
			if err := checkMounts(tx, step, specs[index].Mounts); err != nil {
				return err
			}
			row := newWorkloadRow(step)
			if err := tx.Create(&row).Error; err != nil {
				return translateInsertError(err)
			}
			if err := insertSpec(tx, specs[index]); err != nil {
				return err
			}
		}
		return nil
	})
}

// checkPipelineNames は、パイプラインの name と、step の Workload の name が空いているかを確かめる。
// Tenant をロックした後に呼ぶので、この後で同じ name は増えない。mounts の確認より先に断り、
// 作成を送り直した PaaS に name_taken を返す。
func checkPipelineNames(tx *gorm.DB, pipeline model.Pipeline) error {
	record := pipeline.Record()
	var same int64
	if err := tx.Table("pipelines").Where("tenant_id = ? AND name = ?", record.TenantID.String(), record.Name).Count(&same).Error; err != nil {
		return fmt.Errorf("pipelines の name の確認: %w", err)
	}
	if same > 0 {
		return model.ErrPipelineNameTaken
	}
	names := make([]string, 0, len(pipeline.Steps()))
	for _, step := range pipeline.Steps() {
		names = append(names, step.Name())
	}
	if err := tx.Table("workloads").Where("tenant_id = ? AND name IN ?", record.TenantID.String(), names).Count(&same).Error; err != nil {
		return fmt.Errorf("workloads の name の確認: %w", err)
	}
	if same > 0 {
		return model.ErrNameTaken
	}
	return nil
}

// lockUserVolumes は、全部の step の mounts が指す Volume を、まとめて name の順にロックする
// (step ごとにロックすると、順番がばらつき、他の要求とデッドロックになるため)。
func lockUserVolumes(tx *gorm.DB, tenantID sharedmodel.TenantID, specs []model.SpecRecord) error {
	var mounts []sharedmodel.MountRecord
	for _, spec := range specs {
		mounts = append(mounts, spec.Mounts...)
	}
	return lockedVolumes(tx, tenantID, mounts)
}

// insertPipeline は、pipelines の行を入れる。
func insertPipeline(tx *gorm.DB, record model.PipelineRecord) error {
	row := pipelineRow{
		ID: record.ID.String(), TenantID: record.TenantID.String(), Name: record.Name, TimeoutSeconds: record.TimeoutSeconds,
		CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
	}
	if record.Workspace != nil {
		row.WorkspaceSizeGiB, row.WorkspacePath = &record.Workspace.SizeGiB, &record.Workspace.Path
	}
	if err := tx.Create(&row).Error; err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, gorm.ErrDuplicatedKey) && errors.As(err, &pgErr) && pgErr.ConstraintName == pipelineNameConstraint {
			return model.ErrPipelineNameTaken
		}
		return fmt.Errorf("pipelines の挿入: %w", err)
	}
	return nil
}

// insertWorkspace は、workspace があれば、容量の上限を確かめて、専有の Volume を作る。
// step は順番に1つずつ動くので、共有(ReadWriteMany)は要らない。
func insertWorkspace(tx *gorm.DB, tenant model.TenantRoom, record model.PipelineRecord) error {
	if record.Workspace == nil {
		return nil
	}
	var used int
	err := tx.Table("volumes").Select("COALESCE(SUM(size_gib), 0)").Where("tenant_id = ?", record.TenantID.String()).Scan(&used).Error
	if err != nil {
		return fmt.Errorf("volumes の容量の合計: %w", err)
	}
	if err := tenant.AdmitWorkspace(used, record.Workspace.SizeGiB); err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("workspace の ID の発行: %w", err)
	}
	row := workspaceVolumeRow{
		ID: id.String(), TenantID: record.TenantID.String(), Name: model.WorkspaceVolumeName(record.ID), SizeGiB: record.Workspace.SizeGiB,
		PipelineID: record.ID.String(), CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
	}
	if err := tx.Create(&row).Error; err != nil {
		return fmt.Errorf("workspace の volumes の挿入: %w", err)
	}
	return nil
}
