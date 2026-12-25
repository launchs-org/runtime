package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/controller"
	logcontroller "github.com/launchs-org/runner/log/controller"
	logrepository "github.com/launchs-org/runner/log/repository"
	logservice "github.com/launchs-org/runner/log/service"
	"github.com/launchs-org/shared/database"
)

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
