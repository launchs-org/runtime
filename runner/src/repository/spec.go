// Package repository は runner が使う DB の操作を持つ。Kubernetes の操作は cluster に置く。
package repository

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// ensureWorkload は、Workload があることを確かめる。無ければ model.ErrWorkloadNotFound。
// Spec が無いことと、Workload が無いことを、API で区別するため。
func ensureWorkload(db *gorm.DB, id sharedmodel.WorkloadID) error {
	var found struct {
		ID string `gorm:"column:id"`
	}
	err := db.Table("workloads").Select("id").Where("id = ?", id.String()).Take(&found).Error
	if err != nil {
		return missingAs(err, model.ErrWorkloadNotFound, "workloads の確認")
	}
	return nil
}

// GetSpec は Spec の1つの版を読む。版が無ければ model.ErrSpecNotFound、Workload が無ければ model.ErrWorkloadNotFound。
func (repo *WorkloadRepository) GetSpec(ctx context.Context, id sharedmodel.WorkloadID, version int) (model.Spec, error) {
	db := repo.db.WithContext(ctx)
	if err := ensureWorkload(db, id); err != nil {
		return model.Spec{}, err
	}
	var row specRow
	err := db.Where("workload_id = ? AND version = ?", id.String(), version).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Spec{}, model.ErrSpecNotFound
	}
	if err != nil {
		return model.Spec{}, fmt.Errorf("specs の読み込み: %w", err)
	}
	record, err := row.record()
	if err != nil {
		return model.Spec{}, err
	}
	return model.RestoreSpec(record), nil
}

// ListSpecs は、版の新しい順に、cursor の次から最大 limit 件読む。Workload が無ければ model.ErrWorkloadNotFound。
func (repo *WorkloadRepository) ListSpecs(ctx context.Context, id sharedmodel.WorkloadID, after *model.SpecCursor, limit int) ([]model.Spec, error) {
	db := repo.db.WithContext(ctx)
	if err := ensureWorkload(db, id); err != nil {
		return nil, err
	}
	query := db.Where("workload_id = ?", id.String()).Order("version DESC").Limit(limit)
	if after != nil {
		query = query.Where("version < ?", after.Version)
	}
	var rows []specRow
	if err := query.Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("specs の一覧の読み込み: %w", err)
	}
	specs := make([]model.Spec, 0, len(rows))
	for _, row := range rows {
		record, err := row.record()
		if err != nil {
			return nil, err
		}
		specs = append(specs, model.RestoreSpec(record))
	}
	return specs, nil
}
