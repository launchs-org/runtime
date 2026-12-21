// runner のエントリーポイント。
//
// runner は実行基盤の API サーバー。PaaS から「あるべき状態」を受け取って DB に書く。
// Kubernetes への反映は reconciler が、状態の書き戻しは watcher が行う(dev-docs/concepts.md)。
// このファイルは起動と停止だけを行い、部品の組み立ては wire.go、業務ロジックは持たない。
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

	"github.com/launchs-org/runner/config"
)

// shutdownTimeout は、停止の指示を受けてから、処理中のリクエストが終わるのを待つ上限。
const shutdownTimeout = 15 * time.Second

// main はプログラムの開始地点。実際の処理は run に任せ、ここではエラー時の終了コードだけを扱う。
func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("runner が異常終了しました", "error", err)
		// 終了コード 1 で異常終了を呼び出し元(Docker など)に伝える
		os.Exit(1)
	}
}

// run は起動処理の本体。os.Exit を直接呼ぶと defer が実行されないため、エラーは戻り値で返す。
func run(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("設定の読み込み: %w", err)
	}
	if isHealthcheck(args) {
		return healthcheck(cfg.Addr)
	}

	// Ctrl+C(os.Interrupt)や docker stop(SIGTERM)を受け取ったら ctx がキャンセルされる
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app, err := wire(ctx, cfg, time.Now)
	if err != nil {
		return err
	}
	defer app.close()
	return serve(ctx, app.server)
}

// serve は HTTP サーバーを起動し、停止の指示かサーバーのエラーが来るまで待つ。
func serve(ctx context.Context, server *http.Server) error {
	// ListenAndServe は止まるまで戻らないので、別の goroutine で実行する
	serverErr := make(chan error, 1)
	go func() {
		slog.InfoContext(ctx, "runner を起動しました", "addr", server.Addr)
		serverErr <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErr:
		// ポートが使用中などで起動できなかった場合はここに来る
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		// 処理中のリクエストが終わるのを待ってから停止する
		slog.InfoContext(ctx, "停止処理を開始します")
		// ctx はキャンセル済みなので、キャンセルだけを切り離した context で、停止処理に上限時間を付ける
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}
