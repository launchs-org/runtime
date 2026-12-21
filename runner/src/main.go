// runner のエントリーポイント。
//
// runner は実行基盤の API サーバー。PaaS から「あるべき状態」を受け取って DB に書く。
// Kubernetes への反映は reconciler が、状態の書き戻しは watcher が行う(dev-docs/concepts.md)。
// このファイルでは次のことだけを行い、業務ロジックは持たない。
//   - 設定の読み込み
//   - PostgreSQL と Kubernetes への接続と、DB とクラスタの組み合わせの確認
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
	"github.com/launchs-org/runner/model"
	"github.com/launchs-org/runner/repository"
	"github.com/launchs-org/runner/service"
	"github.com/launchs-org/shared/database"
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
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("設定の読み込み: %w", err)
	}
	paasKey, err := model.NewPaaSKey(cfg.PaaSAPIKey)
	if err != nil {
		return err
	}

	// Ctrl+C(os.Interrupt)や docker stop(SIGTERM)を受け取ったら ctx がキャンセルされる
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// PostgreSQL に接続する(テーブルは事前に migrate が作成する)
	db, err := database.Open(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("データベース接続: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("コネクションプールの取得: %w", err)
	}
	defer sqlDB.Close()

	// Kubernetes クライアントを作成する(この時点ではまだクラスタと通信しない)
	clusterClient, err := cluster.NewClient(cfg.KubeContext)
	if err != nil {
		return fmt.Errorf("Kubernetes クライアント作成: %w", err)
	}
	// 意図しないクラスタに向いていないか確認できるように接続先を出力する
	slog.Info("Kubernetes 接続先", "host", clusterClient.Host())

	// 認証の間違いと、DB とクラスタの取り違えに、起動時に気づけるようにする
	checkCtx, cancelCheck := context.WithTimeout(ctx, 10*time.Second)
	defer cancelCheck()
	clusterUID, err := clusterClient.ClusterUID(checkCtx)
	if err != nil {
		return fmt.Errorf("Kubernetes の認証確認: %w", err)
	}
	if err := repository.NewClusterRepository(db).Verify(checkCtx, clusterUID); err != nil {
		return err
	}
	slog.Info("DB とクラスタの組み合わせを確かめました", "cluster_uid", clusterUID)

	// 下の層から順に依存を組み立てる
	databaseHealth, err := repository.NewDatabaseHealth(db)
	if err != nil {
		return err
	}
	authService := service.NewAuthService(paasKey)
	router := controller.NewRouter(
		controller.NewHealthController(databaseHealth, clusterClient),
		authService,
	)

	// タイムアウトを設定して、遅いクライアントに接続を占有されないようにする。
	// ログの追尾(SSE)は書き込みが長く続くので、段階 7 でその API だけ別の上限にする。
	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,  // ヘッダーの読み込み上限
		ReadTimeout:       30 * time.Second, // リクエスト全体の読み込み上限(Spec は最大で約 1MiB)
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
