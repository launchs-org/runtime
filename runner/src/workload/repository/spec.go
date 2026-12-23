// Package repository は runner が使う DB の操作を持つ。Kubernetes の操作は cluster に置く。
package repository

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// ensureWorkload は、Workload があることを確かめる。無ければ rule.ErrWorkloadNotFound。
// Spec が無いことと、Workload が無いことを、API で区別するため。
func ensureWorkload(db *gorm.DB, id sharedmodel.WorkloadID) error {
	var found struct {
		ID string `gorm:"column:id"`
	}
	err := db.Table("workloads").Select("id").Where("id = ?", id.String()).Take(&found).Error
	if err != nil {
		return table.MissingAs(err, rule.ErrWorkloadNotFound, "workloads の確認")
	}
	return nil
}

// GetSpec は Spec の1つの版を読む。版が無ければ model.ErrSpecNotFound、Workload が無ければ rule.ErrWorkloadNotFound。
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
	if record.Mounts, err = readMounts(db, id, version); err != nil {
		return model.Spec{}, err
	}
	return model.RestoreSpec(record), nil
}

// specSize は、Spec の一覧で、1つの版を返すと応答がどれだけ大きくなるかを表す。
type specSize struct {
	Version      int   `gorm:"column:version"`
	ContentBytes int64 `gorm:"column:content_bytes"`
}

// specSizesSQL は、版の新しい順に、各版の応答の大きさ(秘密でない env の値と files の中身のバイト数)を読む。
// 本文は読まない(大きいものを、使うか決める前に読まないため)。秘密の項目は値を返さないので、数えない。
// 版 0 は「指定なし」(版は 1 から振る)。
const specSizesSQL = `SELECT version,
	COALESCE((SELECT SUM(octet_length(item->>'value')) FROM jsonb_array_elements(COALESCE(env, '[]'::jsonb)) AS item), 0)
	+ COALESCE((SELECT SUM(octet_length(item->>'content')) FROM jsonb_array_elements(COALESCE(files, '[]'::jsonb)) AS item), 0) AS content_bytes
	FROM specs WHERE workload_id = ? AND (? = 0 OR version < ?) ORDER BY version DESC LIMIT ?`

// ListSpecs は、版の新しい順に、cursor の次から読む。Workload が無ければ rule.ErrWorkloadNotFound。
// 件数は最大 limit 件で、中身(env の値と files の中身)の合計が maxContentBytes を超えるところで切る(最低 1 件は返す)。
// 大きい Spec が並んでも、1回の応答と読み込みが大きくならないようにするため。
// 続きがある(件数か大きさで切った)ときは、2つ目の戻り値が true。
// まず大きさだけを読んで返す版を決め、その版の本文だけを読む(切った後の版の本文は読まない)。
func (repo *WorkloadRepository) ListSpecs(ctx context.Context, id sharedmodel.WorkloadID, after *model.SpecCursor, limit int, maxContentBytes int64) ([]model.Spec, bool, error) {
	db := repo.db.WithContext(ctx)
	if err := ensureWorkload(db, id); err != nil {
		return nil, false, err
	}
	afterVersion := 0
	if after != nil {
		afterVersion = after.Version
	}
	var sizes []specSize
	if err := db.Raw(specSizesSQL, id.String(), afterVersion, afterVersion, limit+1).Scan(&sizes).Error; err != nil {
		return nil, false, fmt.Errorf("specs の大きさの読み込み: %w", err)
	}
	versions, more := chooseSpecVersions(sizes, limit, maxContentBytes)
	if len(versions) == 0 {
		return []model.Spec{}, false, nil
	}
	var rows []specRow
	if err := db.Where("workload_id = ? AND version IN ?", id.String(), versions).Order("version DESC").Find(&rows).Error; err != nil {
		return nil, false, fmt.Errorf("specs の一覧の読み込み: %w", err)
	}
	specs := make([]model.Spec, 0, len(rows))
	for _, row := range rows {
		record, err := row.record()
		if err != nil {
			return nil, false, err
		}
		if record.Mounts, err = readMounts(db, id, record.Version); err != nil {
			return nil, false, err
		}
		specs = append(specs, model.RestoreSpec(record))
	}
	return specs, more, nil
}

// chooseSpecVersions は、新しい順の大きさの並びから、返す版を決める。
// limit 件までで、合計が maxContentBytes を超える手前で切る。最初の1件は、それだけで超えていても返す
// (返さないと、cursor が進まず、同じページを繰り返してしまうため)。
// 返さなかった版が残っていれば、2つ目の戻り値が true。
func chooseSpecVersions(sizes []specSize, limit int, maxContentBytes int64) ([]int, bool) {
	var versions []int
	var total int64
	for _, size := range sizes {
		if len(versions) >= limit || (len(versions) > 0 && total+size.ContentBytes > maxContentBytes) {
			return versions, true
		}
		versions = append(versions, size.Version)
		total += size.ContentBytes
	}
	return versions, false
}
