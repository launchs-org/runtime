// watcher のエントリーポイント。
//
// 一定の間隔でクラスタを確認して、DB に反映する。
//   - runner が deleting にしたデプロイが消え終わったら、行を削除する
//   - 削除中でないデプロイの Pod の起動状態を記録する
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/launchs-org/watcher/cluster"
	"github.com/launchs-org/watcher/repository"
	"github.com/launchs-org/watcher/service"
)

// interval は監視する間隔。
const interval = 3 * time.Second

// main はプログラムの開始地点。エラー時は終了コード 1 で終わる。
func main() {
	if err := run(); err != nil {
		slog.Error("watcher が異常終了しました", "error", err)
		os.Exit(1)
	}
}

// run は DB とクラスタに接続して、停止シグナルを受け取るまで監視を繰り返す。
func run() error {
	// Ctrl+C や docker stop を受け取ったら ctx がキャンセルされる
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL が設定されていません")
	}
	deploymentRepository, err := repository.NewDeploymentRepository(databaseURL)
	if err != nil {
		return fmt.Errorf("データベース接続: %w", err)
	}
	clusterClient, err := cluster.NewClient(os.Getenv("KUBE_CONTEXT"))
	if err != nil {
		return fmt.Errorf("Kubernetes クライアント作成: %w", err)
	}
	// runner と違うクラスタを見ると「削除済み」と誤認するので、接続先を確認できるように出力する
	slog.Info("watcher を起動しました", "host", clusterClient.Host())

	// Deployment と Pod のキャッシュを読み込む。読み込む前に確認すると、全部「無い」と誤認してしまう
	slog.Info("クラスタのキャッシュを読み込んでいます")
	if err := clusterClient.Start(ctx); err != nil {
		// 停止シグナルで待つのをやめた場合は、正常な終了とする
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	slog.Info("クラスタのキャッシュを読み込みました")

	deletionService := service.NewDeletionService(deploymentRepository, clusterClient)
	podStatusService := service.NewPodStatusService(deploymentRepository, clusterClient)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		// 失敗してもログに残して、次の回でやり直す
		if err := deletionService.CompleteDeletions(ctx); err != nil && ctx.Err() == nil {
			slog.Error("削除の確認に失敗しました", "error", err)
		}
		if err := podStatusService.Refresh(ctx); err != nil && ctx.Err() == nil {
			slog.Error("Pod の起動状態の確認に失敗しました", "error", err)
		}

		// 停止シグナルが来るか、次の監視の時間になるまで待つ
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
