// Package config は環境変数から runner の設定を読み込む。
package config

import (
	"errors"
	"os"

	"github.com/launchs-org/shared/telemetry"
)

// Config は runner の設定値をまとめた構造体。
type Config struct {
	Telemetry   telemetry.Config // 監視の設定(OTLP の送り先があるか)
	Addr        string           // HTTP サーバーの待ち受けアドレス(例: 127.0.0.1:8080)
	DatabaseURL string           // PostgreSQL の接続文字列
	KubeContext string           // 使用する kubeconfig のコンテキスト(空なら current-context)
	PaaSAPIKey  string           // PaaS の鍵。実行基盤の API のすべての操作ができる
}

// Load は環境変数を読み込んで Config を返す。必須の値が無ければエラーを返す。
// 値の中身の決まり(鍵の長さなど)は model で確かめる。
func Load() (Config, error) {
	cfg := Config{
		Telemetry: telemetry.LoadConfig("runner"),
		// 既定はローカルからのみ受け付ける(コンテナでは compose が 0.0.0.0 を渡す)
		Addr: getEnv("ADDR", "127.0.0.1:8080"),
		// 接続情報と鍵は秘密なので既定値は持たせない
		DatabaseURL: os.Getenv("DATABASE_URL"),
		KubeContext: os.Getenv("KUBE_CONTEXT"),
		PaaSAPIKey:  os.Getenv("PAAS_API_KEY"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL が設定されていません")
	}
	if cfg.PaaSAPIKey == "" {
		return Config{}, errors.New("PAAS_API_KEY が設定されていません")
	}
	return cfg, nil
}

// getEnv は環境変数の値を返す。未設定または空の場合は fallback を返す。
func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
