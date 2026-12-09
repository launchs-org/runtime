// runner の DB マイグレーション。
//
// shared/model の定義に合わせて、テーブル・カラム・インデックスを作成する。
// 何度実行しても問題ない。列の削除や名前変更は行わない。
package main

import (
	"log/slog"
	"os"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/launchs-org/shared/model"
)

// main はマイグレーションを実行し、失敗した場合は終了コード 1 で終わる。
func main() {
	if err := migrate(os.Getenv("DATABASE_URL")); err != nil {
		slog.Error("マイグレーションに失敗しました", "error", err)
		os.Exit(1)
	}
	slog.Info("マイグレーションが完了しました")
}

// migrate は指定した DB に接続して、テーブル定義を反映する。
func migrate(url string) error {
	db, err := gorm.Open(postgres.Open(url), &gorm.Config{})
	if err != nil {
		return err
	}
	// 接続を閉じるために、GORM の内側にあるコネクションプールを取り出す
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	// テーブルを増やしたら、ここに model を追加する
	return db.AutoMigrate(&model.Deployment{})
}
