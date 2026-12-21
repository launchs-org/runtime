// Package repository は runner が使う DB の操作を持つ。Kubernetes の操作は cluster に置く。
package repository

import (
	"context"
	"database/sql"
	"fmt"

	"gorm.io/gorm"

	"github.com/launchs-org/shared/database"
)

// DatabaseHealth は DB に接続できるかを確かめる(GET /healthz)。
type DatabaseHealth struct {
	db *sql.DB
}

// NewDatabaseHealth は DatabaseHealth を作る。
func NewDatabaseHealth(gormDB *gorm.DB) (*DatabaseHealth, error) {
	sqlDB, err := gormDB.DB()
	if err != nil {
		return nil, fmt.Errorf("コネクションプールの取得: %w", err)
	}
	return &DatabaseHealth{db: sqlDB}, nil
}

// Ping は DB に問い合わせて、応答があるかを確かめる。
func (health *DatabaseHealth) Ping(ctx context.Context) error {
	return health.db.PingContext(ctx)
}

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
