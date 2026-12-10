// Package repository は PostgreSQL へのアクセスを担当する。
// 業務上の判断はせず、読み書きだけを行う。
//
// 登録は create.go、取得(一覧と詳細)は find.go、更新(スケーリングと削除で使う)は update.go にある。
package repository

import "gorm.io/gorm"

// DeploymentRepository はデプロイ情報を PostgreSQL に保存する。
type DeploymentRepository struct {
	db *gorm.DB // GORM の接続
}

// NewDeploymentRepository は DeploymentRepository を作成する。
func NewDeploymentRepository(db *gorm.DB) *DeploymentRepository {
	return &DeploymentRepository{db: db}
}
