package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/shared/database"
	"github.com/launchs-org/shared/kube"
	"github.com/launchs-org/shared/service"
	"github.com/launchs-org/shared/telemetry"
	apikeycluster "github.com/launchs-org/watcher/api_key/cluster"
	apikeyrepository "github.com/launchs-org/watcher/api_key/repository"
	apikeyservice "github.com/launchs-org/watcher/api_key/service"
	"github.com/launchs-org/watcher/cluster"
	"github.com/launchs-org/watcher/config"
	historycluster "github.com/launchs-org/watcher/history/cluster"
	historyrepository "github.com/launchs-org/watcher/history/repository"
	historyservice "github.com/launchs-org/watcher/history/service"
	routecluster "github.com/launchs-org/watcher/route/cluster"
	routerepository "github.com/launchs-org/watcher/route/repository"
	routeservice "github.com/launchs-org/watcher/route/service"
	tenantcluster "github.com/launchs-org/watcher/tenant/cluster"
	tenantrepository "github.com/launchs-org/watcher/tenant/repository"
	tenantservice "github.com/launchs-org/watcher/tenant/service"
	usagecluster "github.com/launchs-org/watcher/usage/cluster"
	usagerepository "github.com/launchs-org/watcher/usage/repository"
	usageservice "github.com/launchs-org/watcher/usage/service"
	volumecluster "github.com/launchs-org/watcher/volume/cluster"
	volumerepository "github.com/launchs-org/watcher/volume/repository"
	volumeservice "github.com/launchs-org/watcher/volume/service"
	workloadcluster "github.com/launchs-org/watcher/workload/cluster"
	workloadrepository "github.com/launchs-org/watcher/workload/repository"
	workloadservice "github.com/launchs-org/watcher/workload/service"
)

// verifyTimeout は、起動時の、クラスタの ID の取得と DB との照合に待つ上限。
const verifyTimeout = 10 * time.Second

// kubeletTimeout は、1 つのノードの使用量を待つ上限。応えないノードが、ほかのノードの分を遅らせないようにする。
const kubeletTimeout = 5 * time.Second

// application は、組み立てた部品一式。
type application struct {
	sqlDB     *sql.DB              // 閉じるために持つ
	telemetry *telemetry.Telemetry // 止めるときに、溜まった監視のデータを送り切る
	leader    *database.Leader     // リーダーの選出
	loop      *service.Loop        // リーダーの間の仕事の繰り返し
	exitLoop  *service.Loop        // 終わった Instance を書く仕事の繰り返し(リーダーでなくても動かす)
	usageLoop *service.Loop        // 使用量を集める仕事の繰り返し(遅いノードが状態の書き戻しを待たせないよう、分ける)
	cluster   *cluster.Client      // 写しを受け取るために持つ
}

// wire は、設定から部品を下の層から順に組み立てる。
// 監視を最初に作り、以降のログにトレースの ID が付くようにする。
func wire(ctx context.Context, cfg config.Config, now func() time.Time) (*application, error) {
	monitoring, err := telemetry.Setup(ctx, cfg.Telemetry, os.Stdout)
	if err != nil {
		return nil, fmt.Errorf("監視の初期化: %w", err)
	}
	slog.SetDefault(monitoring.Logger())

	app, err := wireWithTelemetry(ctx, cfg, monitoring, now)
	if err != nil {
		monitoring.Close() // 組み立てに失敗したので、ここまでのログとトレースを送ってから止める
		return nil, err
	}
	return app, nil
}

// wireWithTelemetry は、監視ができた後の部品を組み立てる。
// 認証の間違いと、DB とクラスタの取り違えに、リーダーになる前(起動時)に気づけるよう、組み立ての途中で確かめる。
func wireWithTelemetry(ctx context.Context, cfg config.Config, monitoring *telemetry.Telemetry, now func() time.Time) (*application, error) {
	db, err := database.Open(cfg.DatabaseURL, database.WithMaxOpenConns(10))
	if err != nil {
		return nil, fmt.Errorf("データベース接続: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("コネクションプールの取得: %w", err)
	}
	app, err := wireWithDatabase(ctx, cfg, db, monitoring, now)
	if err != nil {
		_ = sqlDB.Close() // 組み立てに失敗したので閉じるだけ。閉じる失敗は打つ手が無い
		return nil, err
	}
	app.sqlDB = sqlDB
	return app, nil
}

// wireWithDatabase は、DB に接続した後の部品(クラスタの接続、リーダー、仕事の繰り返し)を組み立てる。
func wireWithDatabase(ctx context.Context, cfg config.Config, db *gorm.DB, monitoring *telemetry.Telemetry, now func() time.Time) (*application, error) {
	if err := database.Instrument(db, monitoring.TracerProvider(), monitoring.MeterProvider()); err != nil {
		return nil, err
	}
	clusterClient, err := cluster.NewClient(cfg.KubeContext, monitoring.TracerProvider())
	if err != nil {
		return nil, fmt.Errorf("Kubernetes クライアント作成: %w", err)
	}
	// 意図しないクラスタに向いていないか確認できるように接続先を出力する
	slog.InfoContext(ctx, "Kubernetes 接続先", "host", clusterClient.Host())

	clusterRepository := database.NewClusterRepository(db)
	if err := verifyCluster(ctx, clusterClient, clusterRepository); err != nil {
		return nil, err
	}

	leader, err := database.NewLeader(db, serviceName, database.LeaderOptions{})
	if err != nil {
		return nil, err
	}
	if err := leader.Observe(monitoring.MeterProvider()); err != nil {
		return nil, err
	}
	changes, exitChanges := service.NewQueue(), service.NewQueue()
	exits := historyservice.NewExitQueue(exitChanges)
	clusterClient.NotifyChanges(changes)
	clusterClient.HandlePods(historycluster.NewExitCollector(now, exits))
	historyRepository := historyrepository.NewHistoryRepository(db)
	steps := []service.Step{
		tenantservice.NewTenantStep(tenantrepository.NewTenantRepository(db), tenantcluster.NewClient(clusterClient.Client)),
		// Route の行が残っている間は、向け先の Workload の行を消せないので、先に動かす
		routeservice.NewRouteStep(routerepository.NewRouteRepository(db), routecluster.NewClient(clusterClient.Client)),
		workloadservice.NewWorkloadStep(workloadrepository.NewWorkloadRepository(db), workloadcluster.NewClient(clusterClient.Client), now),
		workloadservice.NewJobStep(workloadrepository.NewWorkloadRepository(db), workloadcluster.NewClient(clusterClient.Client), now),
		// job の結果を書いた後で、後ろの step とパイプラインを判断する
		workloadservice.NewPipelineStep(workloadrepository.NewWorkloadRepository(db), now),
		apikeyservice.NewAPIKeyStep(apikeyrepository.NewAPIKeyRepository(db), apikeycluster.NewClient(clusterClient.Client), now),
		volumeservice.NewVolumeStep(volumerepository.NewVolumeRepository(db), volumecluster.NewClient(clusterClient.Client)),
		historyservice.NewHistoryCleanupStep(historyRepository, cfg.HistoryRetention, now),
	}
	loop := service.NewLoop(serviceName, clusterClient, clusterRepository, steps, cfg.Interval).Watch(changes).Instrument(monitoring.TracerProvider())
	exitSteps := []service.Step{historyservice.NewInstanceExitStep(historyRepository, exits)}
	exitLoop := service.NewLoop(serviceName, clusterClient, clusterRepository, exitSteps, cfg.Interval).Watch(exitChanges).Instrument(monitoring.TracerProvider())
	usageSteps, err := wireUsage(cfg.Usage, db, clusterClient, now)
	if err != nil {
		return nil, err
	}
	usageLoop := service.NewLoop(serviceName, clusterClient, clusterRepository, usageSteps, cfg.Usage.Interval).Instrument(monitoring.TracerProvider())
	return &application{telemetry: monitoring, leader: leader, loop: loop, exitLoop: exitLoop, usageLoop: usageLoop, cluster: clusterClient}, nil
}

// wireUsage は、使用量の機能を組み立てる。Kubernetes 以外で動かすときは、ここで渡す UsageSource を替える。
func wireUsage(cfg config.Usage, db *gorm.DB, clusterClient *cluster.Client, now func() time.Time) ([]service.Step, error) {
	if cfg.KubeletInsecureTLS {
		slog.Warn("kubelet の証明書を確かめません。検証用のクラスタだけで使ってください")
	}
	nodes, err := clusterClient.NewNodeReader(kube.NodeTLS{CAFile: cfg.KubeletCAFile, Insecure: cfg.KubeletInsecureTLS}, kubeletTimeout)
	if err != nil {
		return nil, err
	}
	repository := usagerepository.NewUsageRepository(db)
	return []service.Step{
		usageservice.NewCollectStep(usagecluster.NewKubelet(clusterClient.Client, nodes), repository, now),
		usageservice.NewCompactStep(repository, cfg.Retention, now),
	}, nil
}

// verifyCluster は、DB に記録したクラスタと、今つないでいるクラスタが同じかを確かめる。
func verifyCluster(ctx context.Context, identifier service.ClusterIdentifier, verifier service.ClusterVerifier) error {
	checkCtx, cancel := context.WithTimeout(ctx, verifyTimeout)
	defer cancel()
	clusterUID, err := identifier.ClusterUID(checkCtx)
	if err != nil {
		return fmt.Errorf("Kubernetes の認証確認: %w", err)
	}
	if err := verifier.Verify(checkCtx, clusterUID); err != nil {
		return err
	}
	slog.InfoContext(ctx, "DB とクラスタの組み合わせを確かめました", "cluster_uid", clusterUID)
	return nil
}

// run は、ctx が終わるまで仕事をする。
//
// 写しの受け取りと、終わった Instance の記録は、リーダーでない台も行う。リーダーが止まってから次が決まるまでの間に
// 消えた Instance は、後からは読めないため。代わりに、watch のつなぎは台数分になる。
// 状態の書き戻しと、使用量の収集は、リーダーだけが行う。
func (app *application) run(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	app.cluster.StartCache(runCtx,
		kube.Namespaces, kube.ResourceQuotas, kube.NetworkPolicies, kube.Deployments, kube.Jobs, kube.Pods, kube.Claims, kube.Ingresses)
	exitsDone := make(chan error, 1)
	go func() {
		defer cancel() // 失敗したら、リーダーの仕事も止めて、プロセスごと作り直してもらう
		exitsDone <- app.exitLoop.Run(runCtx)
	}()
	err := app.leader.Run(runCtx, app.lead)
	cancel()
	return errors.Join(err, <-exitsDone)
}

// lead は、リーダーの間の仕事を並べて動かす。どちらかが失敗したら、もう片方も止めて、先に失敗した方のエラーを返す。
//
// 止めた方のエラー(context.Canceled)を混ぜない。混ぜると、リーダーでなくなっただけと扱われて、
// クラスタの取り違えなどの本当の失敗でも、プロセスが止まらなくなるため。
func (app *application) lead(leaderCtx context.Context) error {
	workCtx, cancel := context.WithCancel(leaderCtx)
	defer cancel()
	results := make(chan error, 2)
	for _, loop := range []*service.Loop{app.loop, app.usageLoop} {
		go func() { results <- loop.Run(workCtx) }()
	}
	first := <-results
	cancel()
	second := <-results
	if first != nil {
		return first
	}
	return second
}

// close は、組み立てた部品が持つ接続を閉じる。
// 接続を閉じてから、監視のデータを送り切る(閉じる間のログも送るため)。
func (app *application) close() {
	_ = app.sqlDB.Close() // 終了時の後片付けで、失敗しても打つ手が無い
	app.telemetry.Close()
}
