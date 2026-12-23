package repository

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// lockWorkload は、Tenant を FOR SHARE、Workload を FOR UPDATE でロックしてから、Workload を読む。
// ロックの順番は Tenant → Workload。Tenant の削除の受け付け(Tenant を FOR UPDATE でロックする)と同時に走っても、
// 削除中の Tenant の中を変えてしまわない(dev-docs/database.md の「同時の要求の扱い」)。
//
// ロックと読み込みは、別の文にする。1つの文で JOIN と FOR UPDATE を使うと、PostgreSQL は、ロックを待った後に
// ロックした表の行だけを読み直し、結合した表(今の版の Spec)の行は、待つ前のものを使うことがあるため。
// 別の文なら、ロックを取った後の最新の行を、結合も含めて読めるので、デプロイで版が変わった後でも、ポートの有無が正しい。
// (この環境では、1つの文にしても、古い行を読む症状を再現できていない。決まりとして、別の文を保つ)
func lockWorkload(tx *gorm.DB, id sharedmodel.WorkloadID, mounts ...sharedmodel.MountRecord) (model.Workload, error) {
	// ロックの順番を守るため、Tenant の ID を、ロックせずに先に読む(Workload の Tenant は変わらない)
	var owner struct {
		TenantID string `gorm:"column:tenant_id"`
	}
	if err := tx.Table("workloads").Select("tenant_id").Where("id = ?", id.String()).Take(&owner).Error; err != nil {
		return model.Workload{}, table.MissingAs(err, rule.ErrWorkloadNotFound, "workloads の Tenant の取得")
	}
	if _, err := lockTenant(tx, sharedmodel.TenantID(owner.TenantID), clause.LockingStrengthShare); err != nil {
		return model.Workload{}, err
	}
	// 切り替え先の版が使う Volume は、Workload より先にロックする
	if err := lockedVolumes(tx, sharedmodel.TenantID(owner.TenantID), mounts); err != nil {
		return model.Workload{}, err
	}
	var locked struct {
		ID string `gorm:"column:id"`
	}
	err := tx.Table("workloads").Select("id").Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).Where("id = ?", id.String()).Take(&locked).Error
	if err != nil {
		return model.Workload{}, table.MissingAs(err, rule.ErrWorkloadNotFound, "workloads のロック")
	}
	var view workloadView
	err = workloadQuery(tx).Where("w.id = ?", id.String()).Take(&view).Error
	return restoreWorkload(view, err)
}

// runnerWriteColumns は、runner が変える列を返す。status などの watcher の列には触れない。
func runnerWriteColumns() []string {
	return []string{"count", "spec_version", "restart_generation", "generation", "superseded_versions", "delete_requested_at", "updated_at"}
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
		if err := checkScale(tx, workload, changed); err != nil {
			return err
		}
		if err := checkDelete(tx, workload, changed); err != nil {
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

// checkScale は、台数を 2 以上に変えるときに、今の版が専有の Volume を使っていないかを確かめる。
// Volume の共有かどうかは作った後で変わらず、使われている Volume は消せないので、Volume のロックは要らない。
func checkScale(tx *gorm.DB, before, after model.Workload) error {
	count := after.Count()
	if count == nil || *count <= 1 || (before.Count() != nil && *before.Count() == *count) {
		return nil
	}
	mounts, err := readMounts(tx, after.ID(), after.SpecVersion())
	if err != nil {
		return err
	}
	return checkMounts(tx, after, mounts)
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
	if record.Mounts, err = readMounts(tx, id, version); err != nil {
		return nil, err
	}
	return &record, nil
}

// Deploy は、ロックした Workload の今の版と一番大きい版を読んで plan に渡し、返された変更を、1つのトランザクションで保存する。
// 新しい版の Spec の挿入と、Workload の版の切り替えを分けないので、版が重複したり、存在しない版を指したりしない。
// 一番大きい版は、Workload をロックした後に読む。デプロイは必ず Workload をロックするので、同時に2つのデプロイが同じ番号を取ることは無い。
func (repo *WorkloadRepository) Deploy(ctx context.Context, id sharedmodel.WorkloadID, mounts []sharedmodel.MountRecord, plan func(state model.DeployState) (*model.DeployChange, error)) (model.Workload, error) {
	var result model.Workload
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		workload, err := lockWorkload(tx, id, mounts...)
		if err != nil {
			return err
		}
		current, err := readSpecRecord(tx, id, workload.SpecVersion())
		if err != nil {
			return fmt.Errorf("今の版の Spec の読み込み: %w", err)
		}
		if current == nil {
			return specRowMissing(ctx, id, workload.SpecVersion())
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
		if err := checkMounts(tx, change.Workload, change.Spec.Mounts); err != nil {
			return err
		}
		if err := checkRoutedPorts(tx, id, change.Spec.Ports); err != nil {
			return err
		}
		if err := insertSpec(tx, change.Spec); err != nil {
			return err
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

// specRowMissing は、今の版の Spec の行が無いこと(外部キーがあるので起きないはずの不整合)を、内部のエラーとして返す。
// 「版が見つからない」(404)にはしない。PaaS の入力の誤りではなく、DB の壊れなので、500 にして、ログに残す。
func specRowMissing(ctx context.Context, id sharedmodel.WorkloadID, version int) error {
	slog.ErrorContext(ctx, "今の版の Spec の行がありません。DB の不整合です", "workload_id", id.String(), "spec_version", version)
	return fmt.Errorf("Workload %s の今の版 %d の Spec の行がありません", id, version)
}
