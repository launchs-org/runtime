// runner のエントリーポイント。
//
// runner は Kubernetes 上でコンテナを起動する API サーバーです。
// このファイルでは次のことだけを行い、業務ロジックは持ちません。
//   - 設定の読み込み
//   - PostgreSQL と Kubernetes への接続(認証の確認)
//   - repository / cluster -> service -> controller の組み立て
//   - HTTP サーバーの起動と停止
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/launchs-org/runner/cluster"
	"github.com/launchs-org/runner/config"
	"github.com/launchs-org/runner/controller"
	"github.com/launchs-org/runner/repository"
	"github.com/launchs-org/runner/service"
)

// main はプログラムの開始地点。
// 実際の処理は run に任せ、ここではエラー時の終了コードだけを扱う。
func main() {
	if err := run(); err != nil {
		slog.Error("runner が異常終了しました", "error", err)
		// 終了コード 1 で異常終了を呼び出し元(Docker など)に伝える
		os.Exit(1)
	}
}

// run は起動処理の本体。
// os.Exit を直接呼ぶと defer が実行されないため、エラーは戻り値で返す。
func run() error {
	// 環境変数から設定を読み込む
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("設定の読み込み: %w", err)
	}

	// Ctrl+C(os.Interrupt)や docker stop(SIGTERM)を受け取ったら ctx がキャンセルされる
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// PostgreSQL に接続する(テーブルは事前に runner/migration が作成する)
	db, err := repository.NewDatabase(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("データベース接続: %w", err)
	}
	// 接続を閉じるために、GORM の内側にあるコネクションプールを取り出す
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("コネクションプールの取得: %w", err)
	}
	// run を抜けるときにコネクションをすべて閉じる
	defer sqlDB.Close()

	// Kubernetes クライアントを作成する(この時点ではまだクラスタと通信しない)
	clusterClient, err := cluster.NewClient(cfg.KubeContext, cfg.Namespace)
	if err != nil {
		return fmt.Errorf("Kubernetes クライアント作成: %w", err)
	}
	// 意図しないクラスタに向いていないか確認できるように接続先を出力する
	slog.Info("Kubernetes 接続先", "host", clusterClient.Host(), "namespace", cfg.Namespace)

	// 認証情報や権限の間違いにすぐ気づけるように、起動時に一度確認する
	checkCtx, cancelCheck := context.WithTimeout(ctx, 10*time.Second)
	defer cancelCheck()
	if err := clusterClient.CheckAccess(checkCtx); err != nil {
		return fmt.Errorf("Kubernetes の認証確認: %w", err)
	}
	slog.Info("Kubernetes の認証に成功しました")

	// 下の層から順に依存を組み立てる
	deploymentRepository := repository.NewDeploymentRepository(db) // DB の操作
	deploymentService := service.NewDeploymentService(             // 業務ロジック
		deploymentRepository,
		clusterClient,
		cfg.Namespace,
		cfg.MaxReplicas,
	)
	deploymentController := controller.NewDeploymentController(deploymentService) // HTTP の入出力

	// URL とハンドラーの対応表(ルーター)を作る
	mux := http.NewServeMux()
	deploymentController.Register(mux)
	controller.NewHealthController(clusterClient).Register(mux)

	// タイムアウトを設定して、遅いクライアントに接続を占有されないようにする
	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,  // ヘッダーの読み込み上限
		ReadTimeout:       10 * time.Second, // リクエスト全体の読み込み上限
		WriteTimeout:      30 * time.Second, // レスポンスの書き込み上限
	}

	// ListenAndServe は止まるまで戻らないので、別の goroutine で実行する
	serverErr := make(chan error, 1)
	go func() {
		slog.Info("runner を起動しました", "addr", cfg.Addr)
		serverErr <- server.ListenAndServe()
	}()

	// 「サーバーのエラー」か「停止シグナル」のどちらかが来るまで待つ
	select {
	case err := <-serverErr:
		// ポートが使用中などで起動できなかった場合はここに来る
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		// 処理中のリクエストが終わるのを待ってから停止する
		slog.Info("停止処理を開始します")
		// ctx はキャンセル済みなので、停止処理には新しい context を使う
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}
