package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/logger/config"
	"github.com/launchs-org/logger/controller"
	"github.com/launchs-org/logger/model"
	"github.com/launchs-org/logger/repository"
	loggerservice "github.com/launchs-org/logger/service"
	"github.com/launchs-org/shared/database"
	"github.com/launchs-org/shared/httpobserve"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/service"
	"github.com/launchs-org/shared/telemetry"
)

// serviceName はログとリーダーの選出に使う名前。同じ名前のサービスの中から1台を選ぶ。
const serviceName = "logger"

// lockTimeout は、子の表を作る、捨てるときの、ロックを待つ上限。受け取りと取得を長く止めないための上限。
const lockTimeout = 3 * time.Second

// application は、組み立てた部品一式。
type application struct {
	sqlDB     *sql.DB              // 閉じるために持つ
	telemetry *telemetry.Telemetry // 止めるときに、溜まった監視のデータを送り切る
	server    *http.Server         // 受け取りの HTTP サーバー(全台で動く)
	leader    *database.Leader     // リーダーの選出(片付けは、リーダーだけが行う)
	loop      *service.Loop        // リーダーの間の、パーティションと古いログの片付けの繰り返し
}

// wire は、設定から部品を下の層から順に組み立てる。
// 監視を最初に作り、以降のログにトレースの ID が付くようにする。
func wire(ctx context.Context, cfg config.Config, now func() time.Time) (*application, error) {
	ingestKey, err := sharedmodel.NewSharedKey("LOGGER_INGEST_KEY", cfg.IngestKey)
	if err != nil {
		return nil, err
	}
	retention, err := model.NewRetention(cfg.RetentionDays)
	if err != nil {
		return nil, fmt.Errorf("LOG_RETENTION_DAYS: %w", err)
	}
	accessRetention, err := model.NewRetention(cfg.Access.RetentionDays)
	if err != nil {
		return nil, fmt.Errorf("ACCESS_LOG_RETENTION_DAYS: %w", err)
	}
	policy, err := model.NewEntryPolicy(cfg.MaxLineBytes, retention)
	if err != nil {
		return nil, fmt.Errorf("LOG_MAX_LINE_BYTES: %w", err)
	}
	monitoring, err := telemetry.Setup(ctx, cfg.Telemetry, os.Stdout)
	if err != nil {
		return nil, fmt.Errorf("監視の初期化: %w", err)
	}
	slog.SetDefault(monitoring.Logger())

	app, err := wireWithTelemetry(cfg, settings{ingestKey: ingestKey, retention: retention, accessRetention: accessRetention, policy: policy, monitoring: monitoring, now: now})
	if err != nil {
		monitoring.Close() // 組み立てに失敗したので、ここまでのログとトレースを送ってから止める
		return nil, err
	}
	return app, nil
}

// settings は、監視ができた後の組み立てに配る、検証済みの値。引数が増えすぎないよう、まとめて渡す。
type settings struct {
	ingestKey       sharedmodel.SharedKey
	retention       model.Retention // コンテナのログの保存期間
	accessRetention model.Retention // アクセスログの保存期間
	policy          model.EntryPolicy
	monitoring      *telemetry.Telemetry
	now             func() time.Time // 時計(テストで決められるよう外から受け取る)
}

// maxDatabaseConns は、DB の接続の数の上限。
// 同時の受け取り(8)、リーダーのロック(1)、片付け(1)が全部使っていても、ヘルスチェックの分が残るようにする。
// 足りないと、一斉の送り直しの間、DB は動いているのに /healthz が 503 になるため。
const maxDatabaseConns = 12

// wireWithTelemetry は、監視ができた後の部品を組み立てる。DB に接続し、できた接続を application が持つ。
func wireWithTelemetry(cfg config.Config, input settings) (*application, error) {
	db, err := database.Open(cfg.DatabaseURL, database.WithMaxOpenConns(maxDatabaseConns))
	if err != nil {
		return nil, fmt.Errorf("データベース接続: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("コネクションプールの取得: %w", err)
	}
	app, err := wireWithDatabase(cfg, input, db)
	if err != nil {
		_ = sqlDB.Close() // 組み立てに失敗したので閉じるだけ。閉じる失敗は打つ手が無い
		return nil, err
	}
	app.sqlDB = sqlDB
	return app, nil
}

// wireWithDatabase は、DB に接続した後の部品(受け取り、リーダー、片付けの繰り返し)を組み立てる。
func wireWithDatabase(cfg config.Config, input settings, db *gorm.DB) (*application, error) {
	monitoring := input.monitoring
	if err := database.Instrument(db, monitoring.TracerProvider(), monitoring.MeterProvider()); err != nil {
		return nil, err
	}
	logRepository, accessRepository := repository.NewLogRepository(db, lockTimeout), repository.NewAccessRepository(db, lockTimeout)
	metrics, err := loggerservice.NewIngestMetrics(monitoring.MeterProvider(), "launchs.logger")
	if err != nil {
		return nil, err
	}
	ingestService := loggerservice.NewIngestService(logRepository, input.policy, input.retention, input.now, metrics)
	accessMetrics, err := loggerservice.NewIngestMetrics(monitoring.MeterProvider(), "launchs.logger.access")
	if err != nil {
		return nil, err
	}
	accessService := loggerservice.NewAccessService(accessRepository, model.NewAccessPolicy(input.accessRetention, cfg.Access.KeepClientIP, cfg.Access.Proxies),
		loggerservice.NewAccessLimiter(cfg.Access.LimitPerMin), input.now, accessMetrics)
	databaseHealth, err := database.NewHealth(db)
	if err != nil {
		return nil, err
	}
	auth, gate, refusals := loggerservice.NewAuthService(input.ingestKey), controller.NewIngestGate(), controller.NewRefusalWarner(input.now)
	router := controller.NewRouter(
		controller.NewHealthController(databaseHealth),
		controller.NewIngestController(auth, ingestService, gate, refusals),
		controller.NewIngestController(auth, accessService, gate, refusals),
	)

	leader, err := database.NewLeader(db, serviceName, database.LeaderOptions{})
	if err != nil {
		return nil, err
	}
	if err := leader.Observe(monitoring.MeterProvider()); err != nil {
		return nil, err
	}
	steps := []service.Step{
		loggerservice.NewPartitionStep(logRepository, input.now),
		loggerservice.NewExpireStep(logRepository, input.retention, input.now),
		loggerservice.NewOrphanStep(logRepository, cfg.MaintenanceInterval*2/5),
		loggerservice.NewPartitionStep(accessRepository, input.now),
		loggerservice.NewExpireStep(accessRepository, input.accessRetention, input.now),
		loggerservice.NewOrphanStep(accessRepository, cfg.MaintenanceInterval*2/5),
	}
	// Kubernetes を使わないので、クラスタの確認は無い(nil)
	loop := service.NewLoop(serviceName, nil, nil, steps, cfg.MaintenanceInterval).Instrument(monitoring.TracerProvider())
	observer, err := httpobserve.NewObserver("launchs.logger.api", monitoring.TracerProvider(), monitoring.MeterProvider(), input.now)
	if err != nil {
		return nil, err
	}
	server := newServer(cfg.Addr, router)
	server.Handler = observer.Wrap(server.Handler)
	return &application{telemetry: monitoring, server: server, leader: leader, loop: loop}, nil
}

// newServer は、タイムアウトを設定した HTTP サーバーを作る。遅いクライアントに接続を占有されないようにするため。
func newServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,  // ヘッダーの読み込み上限
		ReadTimeout:       30 * time.Second, // 本文(最大 16MiB)の読み込み上限
		WriteTimeout:      30 * time.Second, // 応答の書き込み上限
	}
}

// close は、組み立てた部品が持つ接続を閉じる。
// 接続を閉じてから、監視のデータを送り切る(閉じる間のログも送るため)。
func (app *application) close() {
	_ = app.sqlDB.Close() // 終了時の後片付けで、失敗しても打つ手が無い
	app.telemetry.Close()
}
