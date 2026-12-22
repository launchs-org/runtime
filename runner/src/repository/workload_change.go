package repository

import (
	"context"
	"fmt"
	"reflect"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// lockWorkload は、Tenant を FOR SHARE、Workload を FOR UPDATE でロックしてから、Workload を読む。
// ロックの順番は Tenant → Workload。Tenant の削除の受け付け(Tenant を FOR UPDATE でロックする)と同時に走っても、
// 削除中の Tenant の中を変えてしまわない(dev-docs/database.md の「同時の要求の扱い」)。
//
// ロックと読み込みは、別の文にする。1つの文で JOIN と FOR UPDATE を使うと、ロックを待った後の読み直しで、
// 結合した表(今の版の Spec)の行が、待つ前の古いものになることがある。
// 別の文なら、ロックを取った後の最新の行を読めるので、デプロイで版が変わった後でも、ポートの有無が正しい。
func lockWorkload(tx *gorm.DB, id sharedmodel.WorkloadID) (model.Workload, error) {
	// ロックの順番を守るため、Tenant の ID を、ロックせずに先に読む(Workload の Tenant は変わらない)
	var owner struct {
		TenantID string `gorm:"column:tenant_id"`
	}
	if err := tx.Table("workloads").Select("tenant_id").Where("id = ?", id.String()).Take(&owner).Error; err != nil {
		return model.Workload{}, missingAs(err, model.ErrWorkloadNotFound, "workloads の Tenant の取得")
	}
	if _, err := lockTenant(tx, sharedmodel.TenantID(owner.TenantID), clause.LockingStrengthShare); err != nil {
		return model.Workload{}, err
	}
	var locked struct {
		ID string `gorm:"column:id"`
	}
	err := tx.Table("workloads").Select("id").Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).Where("id = ?", id.String()).Take(&locked).Error
	if err != nil {
		return model.Workload{}, missingAs(err, model.ErrWorkloadNotFound, "workloads のロック")
	}
	var view workloadView
	err = workloadQuery(tx).Where("w.id = ?", id.String()).Take(&view).Error
	return restoreWorkload(view, err)
}

// runnerWriteColumns は、runner が変える列を返す。status などの watcher の列には触れない。
func runnerWriteColumns() []string {
	return []string{"count", "spec_version", "generation", "delete_requested_at", "updated_at"}
}

// saveWorkload は、変えた Workload を書く。何も変わっていなければ書かない(updated_at も動かさない)。
// 同じ内容の送り直しが、行を変えず、他の変更とのロックの取り合いも起こさないようにするため。
func saveWorkload(tx *gorm.DB, before, after model.Workload) error {
	row := newWorkloadRow(after)
	if reflect.DeepEqual(newWorkloadRow(before), row) {
		return nil
	}
	if err := tx.Model(&workloadRow{}).Where("id = ?", row.ID).Select(runnerWriteColumns()).Updates(&row).Error; err != nil {
		return fmt.Errorf("workloads の更新: %w", err)
	}
	return nil
}

// Update は、1つのトランザクションの中で、Tenant と Workload の行をロックして読み、change を適用して保存する。
// 書くのは runner の列だけ(Select で列を指す)。status などの watcher の列には触れない。変わらなければ書かない。
func (repo *WorkloadRepository) Update(ctx context.Context, id sharedmodel.WorkloadID, change func(workload *model.Workload) error) (model.Workload, error) {
	var updated model.Workload
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		workload, err := lockWorkload(tx, id)
		if err != nil {
			return err
		}
		changed := workload
		if err := change(&changed); err != nil {
			return err
		}
		if err := saveWorkload(tx, workload, changed); err != nil {
			return err
		}
		updated = changed
		return nil
	})
	if err != nil {
		return model.Workload{}, err
	}
	return updated, nil
}

// readSpecRecord は、Spec の1つの版の行を読む。無ければ nil。
func readSpecRecord(tx *gorm.DB, id sharedmodel.WorkloadID, version int) (*model.SpecRecord, error) {
	var rows []specRow
	if err := tx.Where("workload_id = ? AND version = ?", id.String(), version).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("specs の読み込み: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	record, err := rows[0].record()
	if err != nil {
		return nil, err
	}
	return &record, nil
}

// Deploy は、ロックした Workload の今の版と一番大きい版を読んで plan に渡し、返された変更を、1つのトランザクションで保存する。
// 新しい版の Spec の挿入と、Workload の版の切り替えを分けないので、版が重複したり、存在しない版を指したりしない。
// 一番大きい版は、Workload をロックした後に読む。デプロイは必ず Workload をロックするので、同時に2つのデプロイが同じ番号を取ることは無い。
func (repo *WorkloadRepository) Deploy(ctx context.Context, id sharedmodel.WorkloadID, plan func(state model.DeployState) (*model.DeployChange, error)) (model.Workload, error) {
	var result model.Workload
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		workload, err := lockWorkload(tx, id)
		if err != nil {
			return err
		}
		current, err := readSpecRecord(tx, id, workload.SpecVersion())
		if err != nil || current == nil {
			return fmt.Errorf("今の版の Spec の読み込み: %w", orMissing(err))
		}
		var latest int
		if err := tx.Table("specs").Select("COALESCE(MAX(version), 0)").Where("workload_id = ?", id.String()).Scan(&latest).Error; err != nil {
			return fmt.Errorf("specs の最大の版の取得: %w", err)
		}
		change, err := plan(model.DeployState{Workload: workload, Current: *current, LatestVersion: latest})
		if err != nil {
			return err
		}
		result = workload
		if change == nil {
			return nil
		}
		specRow, err := newSpecRow(change.Spec)
		if err != nil {
			return err
		}
		if err := tx.Create(&specRow).Error; err != nil {
			return fmt.Errorf("specs の挿入: %w", err)
		}
		if err := saveWorkload(tx, workload, change.Workload); err != nil {
			return err
		}
		result = change.Workload
		return nil
	})
	if err != nil {
		return model.Workload{}, err
	}
	return result, nil
}

// orMissing は、今の版の行が無いとき(外部キーがあるので起きないはずの不整合)に、原因の無いエラーにならないようにする。
func orMissing(err error) error {
	if err != nil {
		return err
	}
	return model.ErrSpecNotFound
}

// Rollback は、Update と同じロックの下で、指定した版の Spec の行を読んで change に渡し、変わったときだけ保存する。
func (repo *WorkloadRepository) Rollback(ctx context.Context, id sharedmodel.WorkloadID, version int, change func(workload *model.Workload, target *model.SpecRecord) error) (model.Workload, error) {
	var result model.Workload
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		workload, err := lockWorkload(tx, id)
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
