// Package repository は migrate が使う DB の操作を持つ。
package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/shared/database"
	"github.com/launchs-org/shared/model"
)

// ClusterRepository は cluster テーブル(DB とクラスタの組み合わせの記録)を扱う。
// cluster テーブルを書くのは migrate だけ(dev-docs/database.md)。
type ClusterRepository struct {
	db *gorm.DB
}

// NewClusterRepository は ClusterRepository を作る。
func NewClusterRepository(db *gorm.DB) *ClusterRepository {
	return &ClusterRepository{db: db}
}

// RecordIfEmpty は、まだ記録が無ければクラスタを記録する。既に記録があれば何もしない。
// 記録を上書きしないのは、違うクラスタにつないだときに、それを正しい組み合わせとして記録し直さないため。
func (repo *ClusterRepository) RecordIfEmpty(ctx context.Context, cluster model.Cluster) error {
	// 2台の migrate が同時に動いても、1行目だけが入るよう、ぶつかったら何もしない
	err := repo.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&cluster).Error
	if err != nil {
		return fmt.Errorf("クラスタの記録: %w", err)
	}
	return nil
}

// Verify は、記録したクラスタと今のクラスタが同じかを確かめる。
func (repo *ClusterRepository) Verify(ctx context.Context, actualUID string) error {
	return database.VerifyCluster(ctx, repo.db, actualUID)
}
