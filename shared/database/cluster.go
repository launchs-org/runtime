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
