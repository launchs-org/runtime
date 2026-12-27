package repository

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// Delete は、削除を受け付ける。Tenant(FOR SHARE)→ パイプライン(FOR UPDATE)の順にロックし、
// パイプライン、workspace の Volume、全部の step に、削除の受け付けを書く。後は、それぞれの削除の流れで消える。
// 2回目以降は何も変えない。無ければ model.ErrPipelineNotFound。
func (repo *PipelineRepository) Delete(ctx context.Context, id sharedmodel.PipelineID, change func(pipeline *model.Pipeline)) (model.Pipeline, error) {
	var result model.Pipeline
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Tenant を先にロックするために、どの Tenant のものかだけを、ロックせずに読む(Tenant は変わらない)
		var owner struct {
			TenantID string `gorm:"column:tenant_id"`
		}
		if err := tx.Table("pipelines").Select("tenant_id").Where("id = ?", id.String()).Take(&owner).Error; err != nil {
			return table.MissingAs(err, model.ErrPipelineNotFound, "pipelines の Tenant の取得")
		}
		if _, err := lockTenant(tx, sharedmodel.TenantID(owner.TenantID), clause.LockingStrengthShare); err != nil {
			return err
		}
		var locked struct {
			ID string `gorm:"column:id"`
		}
		err := tx.Table("pipelines").Select("id").Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
			Where("id = ?", id.String()).Take(&locked).Error
		if err != nil {
			return table.MissingAs(err, model.ErrPipelineNotFound, "pipelines のロック")
		}
		pipeline, err := readPipeline(tx, id)
		if err != nil {
			return err
		}
		change(&pipeline)
		if err := saveDeletion(tx, pipeline.Record()); err != nil {
			return err
		}
		// step の状態(deleting)を、書いた後の行から読み直して返す
		result, err = readPipeline(tx, id)
		return err
	})
	if errors.Is(err, rule.ErrTenantNotFound) {
		// 読んだ後で Tenant ごと消えた
		return model.Pipeline{}, model.ErrPipelineNotFound
	}
	if err != nil {
		return model.Pipeline{}, err
	}
	return result, nil
}

// saveDeletion は、削除の受け付けを、パイプラインと、まだ受け付けていない Volume と step に書く。順番は Volume → Workload。
func saveDeletion(tx *gorm.DB, record model.PipelineRecord) error {
	if record.DeleteRequestedAt == nil {
		return nil
	}
	columns := map[string]any{"delete_requested_at": *record.DeleteRequestedAt, "updated_at": record.UpdatedAt}
	if err := tx.Table("pipelines").Where("id = ? AND delete_requested_at IS NULL", record.ID.String()).Updates(columns).Error; err != nil {
		return fmt.Errorf("pipelines の更新: %w", err)
	}
	for _, name := range []string{"volumes", "workloads"} {
		if err := tx.Table(name).Where("pipeline_id = ? AND delete_requested_at IS NULL", record.ID.String()).Updates(columns).Error; err != nil {
			return fmt.Errorf("%s の更新: %w", name, err)
		}
	}
	return nil
}
