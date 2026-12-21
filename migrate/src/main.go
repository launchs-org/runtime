// migrate のエントリーポイント。
//
// migrate は、runner、reconciler、watcher、logger より先に1回だけ動かし、終わったら終了する。
//   - DB のマイグレーション(番号付きの SQL)を適用する
//   - DB とクラスタの組み合わせを記録し、確かめる
//
// 失敗したら終了コード 1 で終わる。compose はそのとき他のサービスを起動しない。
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

	"github.com/launchs-org/migrate/config"
)

// runTimeout は、migrate 全体の上限時間。固まったまま他のサービスの起動を止め続けないため。
const runTimeout = 10 * time.Minute

// main はプログラムの開始地点。実際の処理は run に任せ、ここではエラー時の終了コードだけを扱う。
func main() {
	if err := run(); err != nil {
		slog.Error("migrate が失敗しました", "error", err)
		os.Exit(1)
	}
	slog.Info("migrate が終わりました")
}

// run は起動処理の本体。os.Exit を直接呼ぶと defer が実行されないため、エラーは戻り値で返す。
func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("設定の読み込み: %w", err)
	}

	// 停止の指示を受けたら途中でやめる。マイグレーションは SQL ごとのトランザクションなので、途中でやめても壊れない
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()

	app, err := wire(ctx, cfg, time.Now)
	if err != nil {
		return err
	}
	defer app.close()
	return app.service.Run(ctx)
}
