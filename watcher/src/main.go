// watcher のエントリーポイント。
//
// watcher は Kubernetes の状態を読んで DB に書き戻すサービス(Kubernetes → DB)。
// 状態の判断(running、degraded など)、job の結果の記録、削除の完了の確認を行う。Kubernetes の権限は読むだけ。
// 複数台で動かしてよいが、PostgreSQL のロックで選んだリーダーの1台だけが仕事をする。
// このファイルでは次のことだけを行い、業務ロジックは持たない。
//   - 設定の読み込み
//   - PostgreSQL と Kubernetes への接続と、DB とクラスタの組み合わせの確認
//   - repository / cluster -> service の組み立て
//   - リーダーの選出と、仕事の繰り返しの開始と停止
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/launchs-org/shared/database"
	"github.com/launchs-org/watcher/cluster"
	"github.com/launchs-org/watcher/config"
	"github.com/launchs-org/watcher/repository"
	"github.com/launchs-org/watcher/service"
)

// serviceName はログとリーダーの選出に使う名前。同じ名前のサービスの中から1台を選ぶ。
const serviceName = "watcher"

func main() {
	if err := run(); err != nil {
		slog.Error("watcher が異常終了しました", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("設定の読み込み: %w", err)
	}

	// Ctrl+C や docker stop(SIGTERM)を受け取ったら ctx がキャンセルされる
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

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

	// DB とクラスタの取り違えに、リーダーになる前(起動時)に気づけるようにする
	clusterRepository := repository.NewClusterRepository(db)
	checkCtx, cancelCheck := context.WithTimeout(ctx, 10*time.Second)
	defer cancelCheck()
	clusterUID, err := clusterClient.ClusterUID(checkCtx)
	if err != nil {
		return fmt.Errorf("Kubernetes の認証確認: %w", err)
	}
	if err := clusterRepository.Verify(checkCtx, clusterUID); err != nil {
		return err
	}
	slog.Info("DB とクラスタの組み合わせを確かめました", "cluster_uid", clusterUID)

	// 仕事(Step)は段階 1 以降で足す
	loop := service.NewLoop(serviceName, clusterClient, clusterRepository, nil, cfg.Interval)

	leader, err := database.NewLeader(db, serviceName, database.LeaderOptions{})
	if err != nil {
		return err
	}
	slog.Info("watcher を起動しました。リーダーになるのを待ちます", "interval", cfg.Interval)
	return leader.Run(ctx, loop.Run)
}
