// logger のエントリーポイント。
//
// logger は、各ノードの Fluent Bit からコンテナのログを受け取って DB に書くサービス(dev-docs/concepts.md の「ログ」)。
// Kubernetes は使わない。受け取りは全台で行い、パーティションの作成と古いログの片付けだけ、
// PostgreSQL のロックで選んだリーダーの1台が行う。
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

	"github.com/launchs-org/logger/config"
)

// shutdownTimeout は、停止の指示を受けてから、処理中のリクエストが終わるのを待つ上限。
const shutdownTimeout = 15 * time.Second

// main はプログラムの開始地点。実際の処理は run に任せ、ここではエラー時の終了コードだけを扱う。
func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("logger が異常終了しました", "error", err)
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
		return healthcheck(cfg)
	}

	// Ctrl+C や docker stop(SIGTERM)を受け取ったら ctx がキャンセルされる
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app, err := wire(ctx, cfg, time.Now)
	if err != nil {
		return err
	}
	defer app.close()
	return serve(ctx, app)
}

// serve は、HTTP サーバーとリーダーの仕事を動かし、停止の指示か、どちらかのエラーが来るまで待つ。
// 止めるときは、リーダーの仕事の終わりも待つ(片付けの途中で、接続を閉じないため)。
func serve(ctx context.Context, app *application) error {
	workCtx, cancelWork := context.WithCancel(ctx)
	defer cancelWork()

	serverErr := make(chan error, 1)
	go func() {
		slog.InfoContext(ctx, "logger を起動しました", "addr", app.server.Addr)
		serverErr <- app.server.ListenAndServe()
	}()
	leaderErr := make(chan error, 1)
	go func() {
		leaderErr <- app.leader.Run(workCtx, app.loop.Run)
	}()

	var result error
	leaderFinished := false
	select {
	case err := <-serverErr:
		// ポートが使用中などで起動できなかった場合はここに来る
		if !errors.Is(err, http.ErrServerClosed) {
			result = err
		}
	case err := <-leaderErr:
		result, leaderFinished = err, true
	case <-ctx.Done():
		slog.InfoContext(ctx, "停止処理を開始します")
	}
	cancelWork()
	// ctx はキャンセル済みの場合があるので、キャンセルだけを切り離した context で、停止処理に上限時間を付ける
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := app.server.Shutdown(shutdownCtx); err != nil && result == nil {
		result = err
	}
	if !leaderFinished {
		select {
		case err := <-leaderErr:
			if result == nil {
				result = err
			}
		case <-shutdownCtx.Done():
		}
	}
	return result
}
