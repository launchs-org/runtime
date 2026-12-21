package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/migrate/cluster"
	"github.com/launchs-org/migrate/config"
	"github.com/launchs-org/migrate/repository"
	"github.com/launchs-org/migrate/service"
	"github.com/launchs-org/shared/database"
	"github.com/launchs-org/shared/telemetry"
)

// application は、組み立てた部品一式。
type application struct {
	sqlDB     *sql.DB                 // 閉じるために持つ
	telemetry *telemetry.Telemetry    // 止めるときに、溜まった監視のデータを送り切る
	service   *service.MigrateService // 初期化の手順
}

// wire は、設定から部品を下の層から順に組み立てる。now は記録する時刻を作る時計で、テストで決められるよう外から受け取る。
// 監視を最初に作り、以降のログにトレースの ID が付くようにする。
func wire(ctx context.Context, cfg config.Config, now func() time.Time) (*application, error) {
	monitoring, err := telemetry.Setup(ctx, cfg.Telemetry, os.Stdout)
	if err != nil {
		return nil, fmt.Errorf("監視の初期化: %w", err)
	}
	slog.SetDefault(monitoring.Logger())

	app, err := wireWithTelemetry(ctx, cfg, now, monitoring)
	if err != nil {
		monitoring.Close() // 組み立てに失敗したので、ここまでのログとトレースを送ってから止める
		return nil, err
	}
	return app, nil
}

// wireWithTelemetry は、監視ができた後の部品を組み立てる。
func wireWithTelemetry(ctx context.Context, cfg config.Config, now func() time.Time, monitoring *telemetry.Telemetry) (*application, error) {
	db, err := database.Open(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("データベース接続: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("コネクションプールの取得: %w", err)
	}
	app, err := wireWithDatabase(ctx, cfg, db, now, monitoring)
	if err != nil {
		_ = sqlDB.Close() // 組み立てに失敗したので閉じるだけ。閉じる失敗は打つ手が無い
		return nil, err
	}
	return app, nil
}

// wireWithDatabase は、DB に接続した後の部品を組み立てる。
func wireWithDatabase(ctx context.Context, cfg config.Config, db *gorm.DB, now func() time.Time, monitoring *telemetry.Telemetry) (*application, error) {
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("コネクションプールの取得: %w", err)
	}
	if err := database.Instrument(db, monitoring.TracerProvider(), monitoring.MeterProvider()); err != nil {
		return nil, err
	}
	clusterClient, err := cluster.NewClient(cfg.KubeContext, monitoring.TracerProvider())
	if err != nil {
		return nil, fmt.Errorf("Kubernetes クライアント作成: %w", err)
	}
	// 意図しないクラスタに向いていないか確認できるように接続先を出力する
	slog.InfoContext(ctx, "Kubernetes 接続先", "host", clusterClient.Host())

	svc := service.NewMigrateService(
		clusterClient,
		repository.NewMigrationRepository(sqlDB),
		clusterClient,
		repository.NewClusterRepository(db),
		now,
	)
	return &application{sqlDB: sqlDB, telemetry: monitoring, service: svc}, nil
}

// close は、組み立てた部品が持つ接続を閉じる。
// 接続を閉じてから、監視のデータを送り切る。
func (app *application) close() {
	_ = app.sqlDB.Close() // 終了時の後片付けで、失敗しても打つ手が無い
	app.telemetry.Close()
}
