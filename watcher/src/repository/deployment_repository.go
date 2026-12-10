// Package repository は PostgreSQL へのアクセスを担当する。
//
// 削除の確認で使うものは deletion.go、Pod の起動状態の更新で使うものは pod_status.go にある。
package repository

import (
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DeploymentRepository は deployments テーブルを読み書きする。
type DeploymentRepository struct {
	db *gorm.DB // GORM の接続
}

// NewDeploymentRepository は PostgreSQL に接続して DeploymentRepository を作成する。
func NewDeploymentRepository(url string) (*DeploymentRepository, error) {
	db, err := gorm.Open(postgres.Open(url), &gorm.Config{
		// エラーは呼び出し元でログに出すので、GORM 自体のログは止める
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, err
	}
	return &DeploymentRepository{db: db}, nil
}
