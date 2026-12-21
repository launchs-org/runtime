package main

import (
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/launchs-org/migrate/cluster"
	"github.com/launchs-org/migrate/config"
	"github.com/launchs-org/migrate/repository"
	"github.com/launchs-org/migrate/service"
	"github.com/launchs-org/shared/database"
)

// application は、組み立てた部品一式。
type application struct {
	sqlDB   *sql.DB                 // 閉じるために持つ
	service *service.MigrateService // 初期化の手順
}

// wire は、設定から部品を下の層から順に組み立てる。now は記録する時刻を作る時計で、テストで決められるよう外から受け取る。
func wire(cfg config.Config, now func() time.Time) (*application, error) {
	db, err := database.Open(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("データベース接続: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("コネクションプールの取得: %w", err)
	}

	clusterClient, err := cluster.NewClient(cfg.KubeContext)
	if err != nil {
		_ = sqlDB.Close() // 組み立てに失敗したので閉じるだけ。閉じる失敗は打つ手が無い
		return nil, fmt.Errorf("Kubernetes クライアント作成: %w", err)
	}
	// 意図しないクラスタに向いていないか確認できるように接続先を出力する
	slog.Info("Kubernetes 接続先", "host", clusterClient.Host())

	svc := service.NewMigrateService(
		clusterClient,
		repository.NewMigrationRepository(sqlDB),
		clusterClient,
		repository.NewClusterRepository(db),
		now,
	)
	return &application{sqlDB: sqlDB, service: svc}, nil
}

// close は、組み立てた部品が持つ接続を閉じる。
func (app *application) close() {
	_ = app.sqlDB.Close() // 終了時の後片付けで、失敗しても打つ手が無い
}
