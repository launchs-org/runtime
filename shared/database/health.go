package database

import (
	"context"
	"database/sql"
	"fmt"

	"gorm.io/gorm"
)

// Health は DB に接続できるかを確かめる(GET /healthz)。runner と logger が同じ確認をするので、shared に置く。
type Health struct {
	db *sql.DB
}

// NewHealth は Health を作る。
func NewHealth(gormDB *gorm.DB) (*Health, error) {
	sqlDB, err := gormDB.DB()
	if err != nil {
		return nil, fmt.Errorf("コネクションプールの取得: %w", err)
	}
	return &Health{db: sqlDB}, nil
}

// Ping は DB に問い合わせて、応答があるかを確かめる。
func (health *Health) Ping(ctx context.Context) error {
	return health.db.PingContext(ctx)
}
