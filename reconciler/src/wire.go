package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/launchs-org/reconciler/base/rule"
	cleanupcluster "github.com/launchs-org/reconciler/cleanup/cluster"
	cleanuprepository "github.com/launchs-org/reconciler/cleanup/repository"
	cleanupservice "github.com/launchs-org/reconciler/cleanup/service"
	routecluster "github.com/launchs-org/reconciler/route/cluster"
	routerepository "github.com/launchs-org/reconciler/route/repository"
	routeservice "github.com/launchs-org/reconciler/route/service"
	tenantcluster "github.com/launchs-org/reconciler/tenant/cluster"
	tenantrepository "github.com/launchs-org/reconciler/tenant/repository"
	tenantservice "github.com/launchs-org/reconciler/tenant/service"
	volumecluster "github.com/launchs-org/reconciler/volume/cluster"
	volumerepository "github.com/launchs-org/reconciler/volume/repository"
	volumeservice "github.com/launchs-org/reconciler/volume/service"
	workloadcluster "github.com/launchs-org/reconciler/workload/cluster"
	workloadrepository "github.com/launchs-org/reconciler/workload/repository"
	workloadservice "github.com/launchs-org/reconciler/workload/service"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/launchs-org/reconciler/cluster"
	"github.com/launchs-org/reconciler/config"
	"github.com/launchs-org/shared/database"
	"github.com/launchs-org/shared/kube"
	"github.com/launchs-org/shared/secret"
	"github.com/launchs-org/shared/service"
	"github.com/launchs-org/shared/telemetry"
)

// verifyTimeout は、起動時の、クラスタの ID の取得と DB との照合に待つ上限。
const verifyTimeout = 10 * time.Second

// migrationPoll は、作り方の移行で、入れ替えが終わったかを見る間隔。
const migrationPoll = 2 * time.Second

// application は、組み立てた部品一式。
type application struct {
	sqlDB     *sql.DB                            // 閉じるために持つ
	telemetry *telemetry.Telemetry               // 止めるときに、溜まった監視のデータを送り切る
	leader    *database.Leader                   // リーダーの選出
	loop      *service.Loop                      // リーダーの間の仕事の繰り返し
	cluster   *cluster.Client                    // リーダーの間、写しを受け取るために持つ
	migration *workloadservice.ManifestMigration // 作り方の移行(migrate-manifests のときだけ動かす)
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
	cipher, err := secret.NewCipher(cfg.SecretEncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("秘密の値の鍵: %w", err)
	}
	clusterClient, err := cluster.NewClient(cfg.KubeContext, monitoring.TracerProvider())
	if err != nil {
		return nil, fmt.Errorf("Kubernetes クライアント作成: %w", err)
	}
	if cfg.RuntimeClassName == "" {
		// 隔離したランタイムを使わないと、利用者のコンテナがホストのカーネルを直接使う。検証用の環境以外では必ず指定する
		slog.WarnContext(ctx, "RUNTIME_CLASS_NAME が空です。利用者のコンテナを隔離せずに動かします")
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
	// Tenant の反映が失敗した Tenant を、Workload の反映に伝える(2つの Step で同じものを使う)
	tenantResults := rule.NewTenantResults()
	secrets := workloadservice.SecretSource{Open: cipher.Open, Keys: workloadservice.NewAPIKeyIssuer(workloadrepository.NewAPIKeyRepository(db), cipher.APIToken, newKeyID, now, cfg.Network.API().URL())}
	workloadClient := workloadcluster.NewClient(clusterClient.Client, cfg.RuntimeClassName)
	versions := workloadservice.NewVersionCleanup(workloadrepository.NewVersionCleanupRepository(db), workloadClient, cfg.SpecHistoryLimit)
	steps := []service.Step{
		tenantservice.NewTenantStep(tenantrepository.NewTenantRepository(db), tenantcluster.NewClient(clusterClient.Client, cfg.MaxPodsPerTenant), cfg.Network, tenantResults),
		// Tenant の用意(namespace、通信の制限、上限)の後に、中の Volume と Workload を反映する(Volume はマウントより先)
		volumeservice.NewVolumeStep(volumerepository.NewVolumeRepository(db), volumecluster.NewVolumeClient(clusterClient.Client, cfg.StorageClassName, cfg.SharedStorageClassName), tenantResults),
		// 付け替えた後の古い向け先を消す前に、入口を変える
		routeservice.NewRouteStep(routerepository.NewRouteRepository(db), routecluster.NewRouteClient(clusterClient.Client, cfg.IngressClassName), tenantResults),
		workloadservice.NewWorkloadStep(workloadrepository.NewWorkloadRepository(db), workloadClient, secrets, tenantResults),
		workloadservice.NewJobStep(workloadrepository.NewWorkloadRepository(db), workloadClient, secrets, tenantResults, now),
		// 反映の後に、余ったものを片付ける
		cleanupservice.NewCleanupStep(cleanuprepository.NewCleanupRepository(db), cleanupcluster.NewClient(clusterClient.Client), versions, cfg.CleanupInterval, now),
	}
	loop := service.NewLoop(serviceName, clusterClient, clusterRepository, steps, cfg.Interval).Instrument(monitoring.TracerProvider())
	migration := workloadservice.NewManifestMigration(workloadrepository.NewWorkloadRepository(db), workloadrepository.NewManifestMigrationRepository(db), workloadClient, secrets,
		workloadservice.MigrationSettings{Parallel: cfg.MigrationParallel, Poll: migrationPoll, Now: now})
	return &application{telemetry: monitoring, leader: leader, loop: loop, cluster: clusterClient, migration: migration}, nil
}

// newKeyID は、Workload の鍵の ID(UUID v7)を発行する。
func newKeyID() (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("UUID v7 の作成: %w", err)
	}
	return id.String(), nil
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

// lead は、リーダーの間の仕事。Kubernetes の変化を watch で受け取り始めてから、仕事を繰り返す。
// リーダーでなくなると、どちらも止まる(待っている台は、API サーバーに負荷をかけない)。
func (app *application) lead(leaderCtx context.Context) error {
	app.cluster.StartCache(leaderCtx,
		kube.Namespaces, kube.ResourceQuotas, kube.NetworkPolicies, kube.Deployments, kube.Jobs, kube.Services, kube.Claims, kube.Ingresses)
	return app.loop.Run(leaderCtx)
}

// close は、組み立てた部品が持つ接続を閉じる。
// 接続を閉じてから、監視のデータを送り切る(閉じる間のログも送るため)。
func (app *application) close() {
	_ = app.sqlDB.Close() // 終了時の後片付けで、失敗しても打つ手が無い
	app.telemetry.Close()
}
