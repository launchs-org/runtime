package repository

import (
	"context"
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// ManifestMigrationRepository は、作り方の移行の失敗を記録する。
type ManifestMigrationRepository struct {
	db *gorm.DB
}

// NewManifestMigrationRepository は ManifestMigrationRepository を作る。
func NewManifestMigrationRepository(db *gorm.DB) *ManifestMigrationRepository {
	return &ManifestMigrationRepository{db: db}
}

// MarkFailed は、Workload を、作り方の移行に失敗した degraded にする。
// 状態の列は普段は watcher だけが書くが、移行の間は watcher が動いていないので、ここだけの例外にする
// (dev-docs/database.md)。その後に変えられた行(generation が違う)は変えない。
func (repo *ManifestMigrationRepository) MarkFailed(ctx context.Context, record model.WorkloadRecord) error {
	reasons, err := json.Marshal([]map[string]string{{
		"code":    sharedmodel.ReasonMigrationFailed,
		"message": "実行基盤の更新に伴う置き換えが終わりませんでした",
	}})
	if err != nil {
		return fmt.Errorf("理由の組み立て: %w", err)
	}
	err = repo.db.WithContext(ctx).Exec("UPDATE workloads SET status = ?, reasons = ?::jsonb WHERE id = ? AND generation = ?",
		sharedmodel.WorkloadStatusDegraded, string(reasons), record.ID.String(), record.Generation).Error
	if err != nil {
		return fmt.Errorf("workloads の更新: %w", err)
	}
	return nil
}
