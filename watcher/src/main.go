// watcher のエントリーポイント。
//
// watcher は Kubernetes の状態を読んで DB に書き戻すサービス(Kubernetes → DB)。
// 状態の判断(running、degraded など)、job の結果の記録、削除の完了の確認を行う。Kubernetes の権限は読むだけ。
// 複数台で動かしてよいが、状態を書き戻すのは PostgreSQL のロックで選んだリーダーの1台だけ(終わった Instance の記録は、全台が行う)。
// このファイルは起動と停止だけを行い、部品の組み立ては wire.go、業務ロジックは持たない。
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/launchs-org/watcher/config"
)

// serviceName はログとリーダーの選出に使う名前。同じ名前のサービスの中から1台を選ぶ。
const serviceName = "watcher"

// main はプログラムの開始地点。実際の処理は run に任せ、ここではエラー時の終了コードだけを扱う。
func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("watcher が異常終了しました", "error", err)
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

	// Ctrl+C や docker stop(SIGTERM)を受け取ったら ctx がキャンセルされる
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 組み立てる途中で、DB とクラスタの組み合わせまで確かめる
	app, err := wire(ctx, withoutTelemetryForHealthcheck(args, cfg), time.Now)
	if err != nil {
		return err
	}
	defer app.close()

	if isHealthcheck(args) {
		// 組み立てられた(DB に接続でき、クラスタの ID が合う)ことが、ヘルスチェックの結果
		return nil
	}
	slog.InfoContext(ctx, "watcher を起動しました。リーダーになるのを待ちます", "interval", cfg.Interval)
	return app.run(ctx)
}
