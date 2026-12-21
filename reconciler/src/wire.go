package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/launchs-org/reconciler/cluster"
	"github.com/launchs-org/reconciler/config"
	"github.com/launchs-org/shared/database"
	"github.com/launchs-org/shared/service"
)

// verifyTimeout は、起動時の、クラスタの ID の取得と DB との照合に待つ上限。
const verifyTimeout = 10 * time.Second

// application は、組み立てた部品一式。
type application struct {
	sqlDB  *sql.DB          // 閉じるために持つ
	leader *database.Leader // リーダーの選出
	loop   *service.Loop    // リーダーの間の仕事の繰り返し
}

// wire は、設定から部品を下の層から順に組み立てる。
// 認証の間違いと、DB とクラスタの取り違えに、リーダーになる前(起動時)に気づけるよう、組み立ての途中で確かめる。
func wire(ctx context.Context, cfg config.Config) (*application, error) {
	db, err := database.Open(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("データベース接続: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("コネクションプールの取得: %w", err)
	}

	clusterClient, err := cluster.NewClient(cfg.KubeContext)
	if err != nil {
		_ = sqlDB.Close() // 組み立てに失敗したので閉じるだけ。閉じる失敗は打つ手が無い
		return nil, fmt.Errorf("Kubernetes クライアント作成: %w", err)
	}
	// 意図しないクラスタに向いていないか確認できるように接続先を出力する
	slog.Info("Kubernetes 接続先", "host", clusterClient.Host())

	clusterRepository := database.NewClusterRepository(db)
	if err := verifyCluster(ctx, clusterClient, clusterRepository); err != nil {
		_ = sqlDB.Close() // 同上
		return nil, err
	}

	leader, err := database.NewLeader(db, serviceName, database.LeaderOptions{})
	if err != nil {
		_ = sqlDB.Close() // 同上
		return nil, err
	}
	// 仕事(Step)は段階 1 以降で足す
	loop := service.NewLoop(serviceName, clusterClient, clusterRepository, nil, cfg.Interval)
	return &application{sqlDB: sqlDB, leader: leader, loop: loop}, nil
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
	slog.Info("DB とクラスタの組み合わせを確かめました", "cluster_uid", clusterUID)
	return nil
}

// close は、組み立てた部品が持つ接続を閉じる。
func (app *application) close() {
	_ = app.sqlDB.Close() // 終了時の後片付けで、失敗しても打つ手が無い
}
