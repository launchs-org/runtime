// reconciler のエントリーポイント。
//
// reconciler は DB の「あるべき状態」を Kubernetes に反映するサービス(DB → Kubernetes)。
// 複数台で動かしてよいが、PostgreSQL のロックで選んだリーダーの1台だけが仕事をする。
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

	"github.com/launchs-org/reconciler/config"
)

// serviceName はログとリーダーの選出に使う名前。同じ名前のサービスの中から1台を選ぶ。
const serviceName = "reconciler"

// migrationLeaderWait は、作り方の移行がリーダーになるのを待つ時間。
// 直前に止めた reconciler の接続が切れたことに、PostgreSQL が気づくまで(約 25 秒)より長くする。
const migrationLeaderWait = time.Minute

// main はプログラムの開始地点。実際の処理は run に任せ、ここではエラー時の終了コードだけを扱う。
func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("reconciler が異常終了しました", "error", err)
		// 終了コード 1 で異常終了を呼び出し元(Docker など)に伝える
		os.Exit(1)
	}
}

// isManifestMigration は、作り方の移行(`reconciler migrate-manifests`)として起動されたかを返す。
// 他のサービスを起動する前に1回だけ動かし、終わったら終了する(dev-docs/concepts.md の「状態の合わせ方」)。
func isManifestMigration(args []string) bool {
	return len(args) > 0 && args[0] == "migrate-manifests"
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
	if isManifestMigration(args) {
		// リーダーとして動かし、止め忘れた古い reconciler と、置き換えを取り合わないようにする
		if err := app.leader.RunOnce(ctx, migrationLeaderWait, app.migration.Run); err != nil {
			return fmt.Errorf("作り方の移行(古い reconciler が動いていれば、止めてからやり直してください): %w", err)
		}
		slog.InfoContext(ctx, "作り方の移行が終わりました")
		return nil
	}
	slog.InfoContext(ctx, "reconciler を起動しました。リーダーになるのを待ちます", "interval", cfg.Interval)
	return app.leader.Run(ctx, app.loop.Run)
}
