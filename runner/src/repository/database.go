package repository

import (
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// NewDatabase は GORM で PostgreSQL に接続する。
// テーブルの作成はここでは行わない(runner/migration が担当する)。
func NewDatabase(url string) (*gorm.DB, error) {
	return gorm.Open(postgres.Open(url), &gorm.Config{
		// 一意制約違反などを gorm.ErrDuplicatedKey のような共通のエラーに変換する
		TranslateError: true,
		// エラーは呼び出し元でログに出すので、GORM 自体のログは止める
		Logger: logger.Default.LogMode(logger.Silent),
	})
}
