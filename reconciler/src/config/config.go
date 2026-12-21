// Package config は環境変数から reconciler の設定を読み込む。
package config

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/launchs-org/shared/telemetry"
)

// Config は reconciler の設定値をまとめた構造体。
type Config struct {
	Telemetry   telemetry.Config // 監視の設定(OTLP の送り先があるか)
	DatabaseURL string           // PostgreSQL の接続文字列
	KubeContext string           // 使用する kubeconfig のコンテキスト(空なら current-context)
	Interval    time.Duration    // DB とクラスタを見比べる間隔
}

// Load は環境変数を読み込んで Config を返す。必須の値が無い場合や、値が不正な場合はエラーを返す。
func Load() (Config, error) {
	cfg := Config{
		Telemetry:   telemetry.LoadConfig("reconciler"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		KubeContext: os.Getenv("KUBE_CONTEXT"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL が設定されていません")
	}
	interval, err := time.ParseDuration(getEnv("RECONCILE_INTERVAL", "3s"))
	if err != nil || interval <= 0 {
		return Config{}, fmt.Errorf("RECONCILE_INTERVAL は 3s のような正の時間にしてください: %q", os.Getenv("RECONCILE_INTERVAL"))
	}
	cfg.Interval = interval
	return cfg, nil
}

// getEnv は環境変数の値を返す。未設定または空の場合は fallback を返す。
func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
