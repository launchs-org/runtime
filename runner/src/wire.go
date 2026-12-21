package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/cluster"
	"github.com/launchs-org/runner/config"
	"github.com/launchs-org/runner/controller"
	"github.com/launchs-org/runner/model"
	"github.com/launchs-org/runner/repository"
	"github.com/launchs-org/runner/service"
	"github.com/launchs-org/shared/database"
)

// verifyTimeout は、起動時の、クラスタの ID の取得と DB との照合に待つ上限。
const verifyTimeout = 10 * time.Second

// application は、組み立てた部品一式。
type application struct {
	sqlDB  *sql.DB      // 閉じるために持つ
	server *http.Server // 起動する HTTP サーバー
}

// wire は、設定から部品を下の層から順に組み立てる。
// 認証の間違いと、DB とクラスタの取り違えに、起動時に気づけるよう、組み立ての途中で確かめる。
func wire(ctx context.Context, cfg config.Config) (*application, error) {
	paasKey, err := model.NewPaaSKey(cfg.PaaSAPIKey)
	if err != nil {
		return nil, err
	}

	// PostgreSQL に接続する(テーブルは事前に migrate が作成する)
	db, err := database.Open(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("データベース接続: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("コネクションプールの取得: %w", err)
	}

	app, err := wireWithDatabase(ctx, cfg, paasKey, sqlDB, db)
	if err != nil {
		_ = sqlDB.Close() // 組み立てに失敗したので閉じるだけ。閉じる失敗は打つ手が無い
		return nil, err
	}
	return app, nil
}

// wireWithDatabase は、DB に接続した後の部品を組み立てる。
func wireWithDatabase(ctx context.Context, cfg config.Config, paasKey model.PaaSKey, sqlDB *sql.DB, db *gorm.DB) (*application, error) {
	// Kubernetes クライアントを作成する(この時点ではまだクラスタと通信しない)
	clusterClient, err := cluster.NewClient(cfg.KubeContext)
	if err != nil {
		return nil, fmt.Errorf("Kubernetes クライアント作成: %w", err)
	}
	// 意図しないクラスタに向いていないか確認できるように接続先を出力する
	slog.Info("Kubernetes 接続先", "host", clusterClient.Host())

	checkCtx, cancel := context.WithTimeout(ctx, verifyTimeout)
	defer cancel()
	clusterUID, err := clusterClient.ClusterUID(checkCtx)
	if err != nil {
		return nil, fmt.Errorf("Kubernetes の認証確認: %w", err)
	}
	if err := database.NewClusterRepository(db).Verify(checkCtx, clusterUID); err != nil {
		return nil, err
	}
	slog.Info("DB とクラスタの組み合わせを確かめました", "cluster_uid", clusterUID)

	databaseHealth, err := repository.NewDatabaseHealth(db)
	if err != nil {
		return nil, err
	}
	router := controller.NewRouter(
		controller.NewHealthController(databaseHealth, clusterClient),
		service.NewAuthService(paasKey),
	)
	return &application{sqlDB: sqlDB, server: newServer(cfg.Addr, router)}, nil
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
func (app *application) close() {
	_ = app.sqlDB.Close() // 終了時の後片付けで、失敗しても打つ手が無い
}
