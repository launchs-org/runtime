package repository

import (
	"context"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// Rollback は、Update と同じロックの下で、指定した版の Spec の行を読んで change に渡し、変わったときだけ保存する。
func (repo *WorkloadRepository) Rollback(ctx context.Context, id sharedmodel.WorkloadID, version int, change func(workload *model.Workload, target *model.SpecRecord) error) (model.Workload, error) {
	var result model.Workload
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 戻す先の版が使う Volume を、ロックの順番のために先に読む(Spec は作ったら変わらない)
		mounts, err := readMounts(tx, id, version)
		if err != nil {
			return err
		}
		workload, err := lockWorkload(tx, id, mounts...)
		if err != nil {
			return err
		}
		target, err := readSpecRecord(tx, id, version)
		if err != nil {
			return err
		}
		changed := workload
		if err := change(&changed, target); err != nil {
			return err
		}
		// 版が実際に変わるときだけ、戻す先の mounts と、Route が使うポートを確かめる
		if changed.SpecVersion() != workload.SpecVersion() {
			if err := checkMounts(tx, changed, target.Mounts); err != nil {
				return err
			}
			if err := checkRoutedPorts(tx, id, target.Ports); err != nil {
				return err
			}
		}
		if err := saveWorkload(tx, workload, changed); err != nil {
			return err
		}
		result = changed
		return nil
	})
	if err != nil {
		return model.Workload{}, err
	}
	return result, nil
}
