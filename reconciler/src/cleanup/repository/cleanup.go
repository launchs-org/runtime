// Package repository は、DB に行の無いものの片付け について reconciler が DB から読む操作を持つ。書かない(dev-docs/database.md)。
package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/launchs-org/reconciler/cleanup/model"
)

// CleanupRepository は、DB に無いものの片付けに使う読み出し。
type CleanupRepository struct {
	db *gorm.DB
}

// NewCleanupRepository は CleanupRepository を作る。
func NewCleanupRepository(db *gorm.DB) *CleanupRepository {
	return &CleanupRepository{db: db}
}

// ExistingIDs は、DB にある行の ID をすべて返す。削除を受け付けた行も、まだあるものとして入れる。
func (repo *CleanupRepository) ExistingIDs(ctx context.Context) (model.ExistingIDs, error) {
	ids := model.ExistingIDs{Tenants: map[string]bool{}, Workloads: map[string]bool{}, Volumes: map[string]bool{}, Routes: map[string]bool{}}
	for table, found := range map[string]map[string]bool{"tenants": ids.Tenants, "workloads": ids.Workloads, "volumes": ids.Volumes, "routes": ids.Routes} {
		var rows []string
		if err := repo.db.WithContext(ctx).Table(table).Pluck("id", &rows).Error; err != nil {
			return model.ExistingIDs{}, fmt.Errorf("%s の ID の読み込み: %w", table, err)
		}
		for _, id := range rows {
			found[id] = true
		}
	}
	return ids, nil
}
