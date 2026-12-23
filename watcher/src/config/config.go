// Package config は環境変数から watcher の設定を読み込む。
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/launchs-org/shared/telemetry"
)

// maxRetentionDays は、履歴を残す日数の上限(10 年)。日数を時間に直すときに、桁があふれないようにする。
const maxRetentionDays = 3650

// Config は watcher の設定値をまとめた構造体。
type Config struct {
	Telemetry   telemetry.Config // 監視の設定(OTLP の送り先があるか)
	DatabaseURL string           // PostgreSQL の接続文字列
	KubeContext string           // 使用する kubeconfig のコンテキスト(空なら current-context)
	Interval    time.Duration    // クラスタの状態を読んで DB に書き戻す間隔
	// HistoryRetention は、状態の履歴と、終わった Instance の記録を残す期間
	HistoryRetention time.Duration
}

// Load は環境変数を読み込んで Config を返す。必須の値が無い場合や、値が不正な場合はエラーを返す。
func Load() (Config, error) {
	cfg := Config{
		Telemetry:   telemetry.LoadConfig("watcher"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		KubeContext: os.Getenv("KUBE_CONTEXT"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL が設定されていません")
	}
	interval, err := time.ParseDuration(getEnv("WATCH_INTERVAL", "3s"))
	if err != nil || interval <= 0 {
		return Config{}, fmt.Errorf("WATCH_INTERVAL は 3s のような正の時間にしてください: %q", os.Getenv("WATCH_INTERVAL"))
	}
	cfg.Interval = interval
	days, err := strconv.Atoi(getEnv("EVENT_RETENTION_DAYS", "30"))
	if err != nil || days < 1 || days > maxRetentionDays {
		return Config{}, fmt.Errorf("EVENT_RETENTION_DAYS は 1 以上 %d 以下の整数にしてください: %q", maxRetentionDays, os.Getenv("EVENT_RETENTION_DAYS"))
	}
	cfg.HistoryRetention = time.Duration(days) * 24 * time.Hour
	return cfg, nil
}

// getEnv は環境変数の値を返す。未設定または空の場合は fallback を返す。
func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
