package repository

import (
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// mountRow は、spec_mounts の行(runner だけが書く)。
type mountRow struct {
	WorkloadID string `gorm:"column:workload_id;primaryKey"`
	Version    int    `gorm:"column:version;primaryKey"`
	VolumeName string `gorm:"column:volume_name"`
	Path       string `gorm:"column:path;primaryKey"`
	ReadOnly   bool   `gorm:"column:read_only"`
}

// TableName は GORM に、この構造体が spec_mounts テーブルの行であることを伝える。
func (mountRow) TableName() string { return "spec_mounts" }

// insertSpec は、Spec の行と mounts の行を入れる。
func insertSpec(tx *gorm.DB, record model.SpecRecord) error {
	row, err := newSpecRow(record)
	if err != nil {
		return err
	}
	if err := tx.Create(&row).Error; err != nil {
		return fmt.Errorf("specs の挿入: %w", err)
	}
	for _, mount := range record.Mounts {
		mountValue := mountRow{WorkloadID: row.WorkloadID, Version: row.Version, VolumeName: mount.Volume, Path: mount.Path, ReadOnly: mount.ReadOnly}
		if err := tx.Create(&mountValue).Error; err != nil {
			return fmt.Errorf("spec_mounts の挿入: %w", err)
		}
	}
	return nil
}

// readMounts は、Spec の版の mounts を path の順に読む。
func readMounts(db *gorm.DB, id sharedmodel.WorkloadID, version int) ([]sharedmodel.MountRecord, error) {
	var rows []mountRow
	if err := db.Where("workload_id = ? AND version = ?", id.String(), version).Order("path").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("spec_mounts の読み込み: %w", err)
	}
	var mounts []sharedmodel.MountRecord
	for _, row := range rows {
		mounts = append(mounts, sharedmodel.MountRecord{Volume: row.VolumeName, Path: row.Path, ReadOnly: row.ReadOnly})
	}
	return mounts, nil
}

// lockedVolumes は、mounts が指す Volume の行を FOR UPDATE でロックする(同時に2つの Workload が、同じ専有の
// Volume を使わないようにするため)。ロックの順番は Tenant → Volume → Workload なので、Workload をロックする前に呼ぶ。
func lockedVolumes(tx *gorm.DB, tenantID sharedmodel.TenantID, mounts []sharedmodel.MountRecord) error {
	if len(mounts) == 0 {
		return nil
	}
	names := make([]string, 0, len(mounts))
	for _, mount := range mounts {
		names = append(names, mount.Volume)
	}
	var ids []string
	// name の順にロックして、2つの要求が互いを待つことを避ける
	err := tx.Table("volumes").Select("id").Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
		Where("tenant_id = ? AND name IN ?", tenantID.String(), names).Order("name").Find(&ids).Error
	if err != nil {
		return fmt.Errorf("volumes のロック: %w", err)
	}
	return nil
}

// otherUsersSQL は、Volume(v)を使っている、指定した以外の Workload があるか。終わった job は数えない。
// 同じパイプラインの step も数えない(順番に1つずつ動くので、同時に書かない)。2つ目の引数は、パイプラインの ID(step でなければ空)。
const otherUsersSQL = `EXISTS (SELECT 1 FROM workloads w JOIN spec_mounts m ON ` + table.MountInUseSQL + `
	WHERE w.tenant_id = v.tenant_id AND m.volume_name = v.name AND w.id <> ? AND NOT (w.type = 'job' AND w.finished_at IS NOT NULL)
	AND (w.pipeline_id IS NULL OR w.pipeline_id::text <> ?))`

// checkMounts は、Workload が mounts を持ってよいかを確かめる。Volume の行をロックした後に呼ぶ。
func checkMounts(tx *gorm.DB, workload model.Workload, mounts []sharedmodel.MountRecord) error {
	if len(mounts) == 0 {
		return nil
	}
	names := make([]string, 0, len(mounts))
	for _, mount := range mounts {
		names = append(names, mount.Volume)
	}
	pipelineID := ""
	if id := workload.Record().PipelineID; id != nil {
		pipelineID = id.String()
	}
	var rows []struct {
		Name        string `gorm:"column:name"`
		Shared      bool   `gorm:"column:shared"`
		Deleting    bool   `gorm:"column:deleting"`
		UsedByOther bool   `gorm:"column:used_by_other"`
		PipelineID  string `gorm:"column:pipeline_id"`
	}
	err := tx.Table("volumes AS v").
		Select("v.name, v.shared, (v.delete_requested_at IS NOT NULL) AS deleting, "+otherUsersSQL+" AS used_by_other, COALESCE(v.pipeline_id::text, '') AS pipeline_id",
			workload.ID().String(), pipelineID).
		Where("v.tenant_id = ? AND v.name IN ?", workload.TenantID().String(), names).Find(&rows).Error
	if err != nil {
		return fmt.Errorf("volumes の確認: %w", err)
	}
	volumes := make(map[string]model.MountedVolume, len(rows))
	for _, row := range rows {
		volumes[row.Name] = model.MountedVolume{Shared: row.Shared, Deleting: row.Deleting, UsedByOther: row.UsedByOther,
			OtherWorkspace: row.PipelineID != "" && row.PipelineID != pipelineID}
	}
	return model.CheckMounts(mounts, volumes, workload.Count())
}
