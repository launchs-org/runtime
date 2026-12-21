// Package repository は reconciler が使う DB の操作を持つ。
package repository

import (
	"context"

	"gorm.io/gorm"

	"github.com/launchs-org/shared/database"
)

// ClusterRepository は DB に記録したクラスタを読む(書くのは migrate だけ)。
type ClusterRepository struct {
	db *gorm.DB
}

// NewClusterRepository は ClusterRepository を作る。
func NewClusterRepository(db *gorm.DB) *ClusterRepository {
	return &ClusterRepository{db: db}
}

// Verify は、記録したクラスタと今のクラスタが同じかを確かめる。
func (repo *ClusterRepository) Verify(ctx context.Context, actualUID string) error {
	return database.VerifyCluster(ctx, repo.db, actualUID)
}
