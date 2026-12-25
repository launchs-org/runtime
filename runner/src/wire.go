package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"gorm.io/gorm"

	apikeymodel "github.com/launchs-org/runner/api_key/model"
	apikeyrepository "github.com/launchs-org/runner/api_key/repository"
	apikeyservice "github.com/launchs-org/runner/api_key/service"
	"github.com/launchs-org/runner/cluster"
	"github.com/launchs-org/runner/config"
	"github.com/launchs-org/runner/controller"
	historycontroller "github.com/launchs-org/runner/history/controller"
	historyrepository "github.com/launchs-org/runner/history/repository"
	historyservice "github.com/launchs-org/runner/history/service"
	logcontroller "github.com/launchs-org/runner/log/controller"
	logrepository "github.com/launchs-org/runner/log/repository"
	logservice "github.com/launchs-org/runner/log/service"
	"github.com/launchs-org/runner/registry"
	routecontroller "github.com/launchs-org/runner/route/controller"
	routemodel "github.com/launchs-org/runner/route/model"
	routerepository "github.com/launchs-org/runner/route/repository"
	routeservice "github.com/launchs-org/runner/route/service"
	tenantcontroller "github.com/launchs-org/runner/tenant/controller"
	tenantmodel "github.com/launchs-org/runner/tenant/model"
	tenantrepository "github.com/launchs-org/runner/tenant/repository"
	tenantservice "github.com/launchs-org/runner/tenant/service"
	usagecontroller "github.com/launchs-org/runner/usage/controller"
	usagerepository "github.com/launchs-org/runner/usage/repository"
	usageservice "github.com/launchs-org/runner/usage/service"
	volumecontroller "github.com/launchs-org/runner/volume/controller"
	volumemodel "github.com/launchs-org/runner/volume/model"
	volumerepository "github.com/launchs-org/runner/volume/repository"
	volumeservice "github.com/launchs-org/runner/volume/service"
	workloadcluster "github.com/launchs-org/runner/workload/cluster"
	workloadcontroller "github.com/launchs-org/runner/workload/controller"
	workloadmodel "github.com/launchs-org/runner/workload/model"
	workloadrepository "github.com/launchs-org/runner/workload/repository"
	workloadservice "github.com/launchs-org/runner/workload/service"
	"github.com/launchs-org/shared/database"
	"github.com/launchs-org/shared/httpobserve"
	"github.com/launchs-org/shared/secret"
	"github.com/launchs-org/shared/telemetry"
)

// verifyTimeout は、起動時の、クラスタの ID の取得と DB との照合に待つ上限。
const verifyTimeout = 10 * time.Second

// instanceTimeout は、Instance の一覧で Kubernetes への問い合わせを待つ上限。
const instanceTimeout = 5 * time.Second

// registryTimeout は、レジストリへの1回の問い合わせに待つ上限。
// Workload の作成の要求を待たせたままにしないよう、短くする(dev-docs/specs/02-workload.md)。
const registryTimeout = 10 * time.Second

// followConns は、ログの追尾の全体で使う DB の接続の上限。runner の接続の合計(40)の内数にする。
const followConns = 10

// 追尾の間隔(dev-docs/specs/07-logs.md)。
const (
	followPoll      = time.Second
	followKeepalive = 15 * time.Second
	followLinger    = 10 * time.Second
)

// settings は、組み立ての間、部品に配る共通の入力。引数が増えすぎないよう、まとめて渡す。
type settings struct {
	cfg        config.Config
	paasKey    apikeymodel.PaaSKey
	cipher     *secret.Cipher // 秘密の値の暗号化(鍵の形は、起動時に確かめる)
	monitoring *telemetry.Telemetry
	now        func() time.Time // 時計(テストで決められるよう外から受け取る)
}

// application は、組み立てた部品一式。
type application struct {
	sqlDB     *sql.DB              // 閉じるために持つ
	followDB  *sql.DB              // ログの追尾の専用の接続。閉じるために持つ
	telemetry *telemetry.Telemetry // 止めるときに、溜まった監視のデータを送り切る
	server    *http.Server         // 起動する HTTP サーバー
}

// wire は、設定から部品を下の層から順に組み立てる。
// 監視を最初に作り、以降のログにトレースの ID が付くようにする。
func wire(ctx context.Context, cfg config.Config, now func() time.Time) (*application, error) {
	paasKey, err := apikeymodel.NewPaaSKey(cfg.PaaSAPIKey)
	if err != nil {
		return nil, err
	}
	cipher, err := secret.NewCipher(cfg.SecretEncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("SECRET_ENCRYPTION_KEY: %w", err)
	}
	monitoring, err := telemetry.Setup(ctx, cfg.Telemetry, os.Stdout)
	if err != nil {
		return nil, fmt.Errorf("監視の初期化: %w", err)
	}
	slog.SetDefault(monitoring.Logger())

	app, err := wireWithTelemetry(ctx, settings{cfg: cfg, paasKey: paasKey, cipher: cipher, monitoring: monitoring, now: now})
	if err != nil {
		monitoring.Close() // 組み立てに失敗したので、ここまでのログとトレースを送ってから止める
		return nil, err
	}
	return app, nil
}

// wireWithTelemetry は、監視ができた後の部品を組み立てる。
// 認証の間違いと、DB とクラスタの取り違えに、起動時に気づけるよう、組み立ての途中で確かめる。
func wireWithTelemetry(ctx context.Context, input settings) (*application, error) {
	// PostgreSQL に接続する(テーブルは事前に migrate が作成する)
	db, err := database.Open(input.cfg.DatabaseURL, database.WithMaxOpenConns(40-followConns))
	if err != nil {
		return nil, fmt.Errorf("データベース接続: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("コネクションプールの取得: %w", err)
	}

	app, err := wireWithDatabase(ctx, input, db)
	if err != nil {
		_ = sqlDB.Close() // 組み立てに失敗したので閉じるだけ。閉じる失敗は打つ手が無い
		return nil, err
	}
	app.sqlDB = sqlDB

	// 全部の API を計測で包む(/healthz は Wrap の中で外す)
	observer, err := httpobserve.NewObserver("launchs.runner.api", input.monitoring.TracerProvider(), input.monitoring.MeterProvider(), input.now,
		httpobserve.WithLongLived(isFollow))
	if err != nil {
		app.closeDatabases() // 同上
		return nil, err
	}
	app.server.Handler = observer.Wrap(app.server.Handler)
	return app, nil
}

// wireWithDatabase は、DB に接続した後の部品を組み立てる。
func wireWithDatabase(ctx context.Context, input settings, db *gorm.DB) (*application, error) {
	cfg, monitoring := input.cfg, input.monitoring
	if err := database.Instrument(db, monitoring.TracerProvider(), monitoring.MeterProvider()); err != nil {
		return nil, err
	}
	// Kubernetes クライアントを作成する(この時点ではまだクラスタと通信しない)
	clusterClient, err := cluster.NewClient(cfg.KubeContext, monitoring.TracerProvider())
	if err != nil {
		return nil, fmt.Errorf("Kubernetes クライアント作成: %w", err)
	}
	// 意図しないクラスタに向いていないか確認できるように接続先を出力する
	slog.InfoContext(ctx, "Kubernetes 接続先", "host", clusterClient.Host())

	checkCtx, cancel := context.WithTimeout(ctx, verifyTimeout)
	defer cancel()
	clusterUID, err := clusterClient.ClusterUID(checkCtx)
	if err != nil {
		return nil, fmt.Errorf("Kubernetes の認証確認: %w", err)
	}
	if err := database.NewClusterRepository(db).Verify(checkCtx, clusterUID); err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "DB とクラスタの組み合わせを確かめました", "cluster_uid", clusterUID)

	databaseHealth, err := database.NewHealth(db)
	if err != nil {
		return nil, err
	}
	logs, logFollows, followDB, err := wireLogs(db, input)
	if err != nil {
		return nil, err
	}
	authService := apikeyservice.NewAuthService(input.paasKey, apikeyrepository.NewAPIKeyRepository(db), input.cipher.APIToken)
	router := controller.NewRouter(
		controller.NewHealthController(databaseHealth, clusterClient),
		controller.Access{
			Authenticator: authService, Authorizer: authService,
			Limiter: apikeyservice.NewKeyLimiter(cfg.WorkloadKeyRate, cfg.WorkloadKeyBurst, input.now),
		},
		append(wireWorkloads(db, input, clusterClient), wireTenants(db, input), wireVolumes(db, input), wireRoutes(db, input), wireHistory(db), wireUsage(db, input), logs),
	)
	server := newServer(cfg.Addr, router)
	// Shutdown は処理中の要求が終わるのを待つだけなので、追尾はこちらから閉じる
	server.RegisterOnShutdown(logFollows.Close)
	return &application{telemetry: monitoring, server: server, followDB: followDB}, nil
}

// wireWorkloads は、Workload(Spec を含む)と Instance の機能を組み立てる。
func wireWorkloads(db *gorm.DB, input settings, clusterClient *cluster.Client) []controller.Feature {
	workloads := workloadrepository.NewWorkloadRepository(db)
	workloadService := workloadservice.NewWorkloadService(workloadservice.WorkloadDependencies{
		Store: workloads, Tenants: workloads, Images: registry.NewClient(registryTimeout, registry.NewGuard(input.cfg.RegistryAllowedCIDRs)),
		Sealer: input.cipher, Opener: input.cipher, NewID: workloadmodel.NewWorkloadID, Now: input.now, Limits: input.cfg.Limits,
	})
	instanceService := workloadservice.NewInstanceService(workloads, workloadcluster.NewInstanceCluster(clusterClient.Client), instanceTimeout)
	return []controller.Feature{
		workloadcontroller.NewWorkloadController(workloadService, input.cfg.ClusterDomain),
		workloadcontroller.NewInstanceController(instanceService),
	}
}

// wireTenants は、Tenant の機能を組み立てる。
func wireTenants(db *gorm.DB, input settings) controller.Feature {
	tenants := tenantservice.NewTenantService(tenantrepository.NewTenantRepository(db), tenantmodel.NewTenantID, input.now, input.cfg.DefaultQuota)
	return tenantcontroller.NewTenantController(tenants)
}

// wireVolumes は、Volume の機能を組み立てる。
func wireVolumes(db *gorm.DB, input settings) controller.Feature {
	volumes := volumeservice.NewVolumeService(volumerepository.NewVolumeRepository(db), volumemodel.NewVolumeID, input.now, input.cfg.Limits.MaxVolumeGiB)
	return volumecontroller.NewVolumeController(volumes)
}

// wireRoutes は、Route の機能を組み立てる。
func wireRoutes(db *gorm.DB, input settings) controller.Feature {
	return routecontroller.NewRouteController(routeservice.NewRouteService(routerepository.NewRouteRepository(db), routemodel.NewRouteID, input.now))
}

// wireHistory は、状態の履歴の機能を組み立てる。
func wireHistory(db *gorm.DB) controller.Feature {
	return historycontroller.NewHistoryController(historyservice.NewHistoryService(historyrepository.NewHistoryRepository(db)))
}

// wireUsage は、使用量の機能を組み立てる。
func wireUsage(db *gorm.DB, input settings) controller.Feature {
	return usagecontroller.NewUsageController(usageservice.NewUsageService(usagerepository.NewUsageRepository(db), input.now))
}

// wireLogs は、ログの機能を組み立てる。追尾は、止めるときに閉じられるよう、別にも返す。
func wireLogs(db *gorm.DB, input settings) (controller.Feature, *logservice.LogFollowService, *sql.DB, error) {
	logs := logrepository.NewLogRepository(db)
	follows, followDB, err := wireLogFollows(input, logs)
	if err != nil {
		return nil, nil, nil, err
	}
	return logcontroller.NewLogController(logservice.NewLogService(logs, logs, logs), follows, input.now), follows, followDB, nil
}

// wireLogFollows は、ログの追尾を組み立てる。接続は専用にし、毎秒の読み込みをトレースの区間にしないよう、
// DB の計測を付けない。
func wireLogFollows(input settings, workloads logservice.LogWorkloadReader) (*logservice.LogFollowService, *sql.DB, error) {
	metrics, err := logservice.NewFollowMetrics(input.monitoring.MeterProvider().Meter("launchs.runner.api"))
	if err != nil {
		return nil, nil, err
	}
	db, err := database.Open(input.cfg.DatabaseURL, database.WithMaxOpenConns(followConns))
	if err != nil {
		return nil, nil, fmt.Errorf("ログの追尾のデータベース接続: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, nil, fmt.Errorf("コネクションプールの取得: %w", err)
	}
	follows := logservice.NewLogFollowService(logservice.LogFollowSettings{
		Tail: logrepository.NewLogTailRepository(db), Workloads: workloads, Metrics: metrics,
		Timing: logservice.FollowTiming{Poll: followPoll, Keepalive: followKeepalive, Linger: followLinger},
		Max:    input.cfg.MaxLogFollows, Now: input.now,
	})
	return follows, sqlDB, nil
}

// isFollow は、ログの追尾の呼び出しかを返す。長くつなぎ続けるので、計測の扱いを分けるために使う。
func isFollow(request *http.Request) bool {
	return request.Method == http.MethodGet && strings.HasPrefix(request.URL.Path, "/api/v1/workloads/") &&
		strings.HasSuffix(request.URL.Path, "/logs") && request.URL.Query().Get("follow") == "true"
}

// newServer は、タイムアウトを設定した HTTP サーバーを作る。遅いクライアントに接続を占有されないようにするため。
// ログの追尾(SSE)は書き込みが長く続くので、段階 7 でその API だけ別の上限にする。
func newServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,  // ヘッダーの読み込み上限
		ReadTimeout:       30 * time.Second, // リクエスト全体の読み込み上限(Spec は最大で約 1MiB)
		WriteTimeout:      30 * time.Second, // レスポンスの書き込み上限
	}
}

// close は、組み立てた部品が持つ接続を閉じる。
// 接続を閉じてから、監視のデータを送り切る。
func (app *application) close() {
	app.closeDatabases()
	app.telemetry.Close()
}

// closeDatabases は、DB の接続を閉じる。
func (app *application) closeDatabases() {
	_ = app.sqlDB.Close()    // 終了時の後片付けで、失敗しても打つ手が無い
	_ = app.followDB.Close() // 同上
}
