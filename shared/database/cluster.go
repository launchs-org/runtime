package database

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/launchs-org/shared/model"
)

// VerifyCluster は、DB に記録したクラスタと、今つないでいるクラスタが同じかを確かめる。
// runner、reconciler、watcher は起動時にこれを呼び、違えば何もせずに止まる。
// 違うクラスタを見たまま動くと、reconciler が「DB に無いもの」を全部消してしまうため。
func VerifyCluster(ctx context.Context, db *gorm.DB, actualUID string) error {
	var cluster model.Cluster
	err := db.WithContext(ctx).Take(&cluster).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.ErrClusterNotRecorded
	}
	if err != nil {
		return fmt.Errorf("クラスタの記録の読み込み: %w", err)
	}
	return cluster.Verify(actualUID)
}

// ClusterRepository は、DB に記録したクラスタを読む(書くのは migrate だけ。dev-docs/database.md)。
// runner、reconciler、watcher が、起動時とリーダーになるときに、DB とクラスタの組み合わせを確かめるのに使う。
type ClusterRepository struct {
	db *gorm.DB
}

// NewClusterRepository は ClusterRepository を作る。
func NewClusterRepository(db *gorm.DB) *ClusterRepository {
	return &ClusterRepository{db: db}
}

// Verify は、記録したクラスタと今のクラスタが同じかを確かめる。
func (repo *ClusterRepository) Verify(ctx context.Context, actualUID string) error {
	return VerifyCluster(ctx, repo.db, actualUID)
}
