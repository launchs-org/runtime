// migrate のエントリーポイント。
//
// migrate は、runner、reconciler、watcher、logger より先に1回だけ動かし、終わったら終了する。
//   - DB のマイグレーション(番号付きの SQL)を適用する
//   - DB とクラスタの組み合わせを記録し、確かめる
//
// 失敗したら終了コード 1 で終わる。compose はそのとき他のサービスを起動しない。
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/launchs-org/migrate/cluster"
	"github.com/launchs-org/migrate/config"
	"github.com/launchs-org/migrate/repository"
	"github.com/launchs-org/migrate/service"
	"github.com/launchs-org/shared/database"
)

func main() {
	if err := run(); err != nil {
		slog.Error("migrate が失敗しました", "error", err)
		os.Exit(1)
	}
	slog.Info("migrate が終わりました")
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("設定の読み込み: %w", err)
	}

	// 停止の指示を受けたら途中でやめる。マイグレーションは SQL ごとのトランザクションなので、途中でやめても壊れない
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// 固まったまま他のサービスの起動を止め続けないよう、全体に上限時間を付ける
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	db, err := database.Open(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("データベース接続: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("コネクションプールの取得: %w", err)
	}
	defer sqlDB.Close()

	clusterClient, err := cluster.NewClient(cfg.KubeContext)
	if err != nil {
		return fmt.Errorf("Kubernetes クライアント作成: %w", err)
	}
	// 意図しないクラスタに向いていないか確認できるように接続先を出力する
	slog.Info("Kubernetes 接続先", "host", clusterClient.Host())

	svc := service.NewMigrateService(
		repository.NewMigrationRepository(sqlDB),
		clusterClient,
		repository.NewClusterRepository(db),
		time.Now,
	)
	return svc.Run(ctx)
}
