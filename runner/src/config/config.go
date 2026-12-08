// Package config は環境変数から runner の設定を読み込む。
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

// Config は runner の設定値をまとめた構造体。
type Config struct {
	Addr        string // HTTP サーバーの待ち受けアドレス(例: 127.0.0.1:8080)
	DatabaseURL string // PostgreSQL の接続文字列
	Namespace   string // コンテナを起動する Kubernetes の namespace
	KubeContext string // 使用する kubeconfig のコンテキスト(空なら current-context)
	MaxReplicas int32  // 1回のリクエストで指定できるレプリカ数の上限
}

// Load は環境変数を読み込んで Config を返す。
// 必須の値が無い場合や、値が不正な場合はエラーを返す。
func Load() (Config, error) {
	cfg := Config{
		// 認証がまだ無いので、デフォルトはローカルからのみ受け付ける
		Addr: getEnv("ADDR", "127.0.0.1:8080"),
		// 接続情報にはパスワードを含むのでデフォルト値は持たせない
		DatabaseURL: os.Getenv("DATABASE_URL"),
		Namespace:   getEnv("K8S_NAMESPACE", "default"),
		KubeContext: os.Getenv("KUBE_CONTEXT"),
	}

	// DATABASE_URL は必須
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL が設定されていません")
	}

	// 環境変数は文字列なので、10進数の 32bit 整数に変換する
	maxReplicas, err := strconv.ParseInt(getEnv("MAX_REPLICAS", "100"), 10, 32)
	if err != nil || maxReplicas < 1 {
		return Config{}, fmt.Errorf("MAX_REPLICAS は 1 以上の整数にしてください: %q", os.Getenv("MAX_REPLICAS"))
	}
	cfg.MaxReplicas = int32(maxReplicas)

	return cfg, nil
}

// getEnv は環境変数の値を返す。未設定または空の場合は fallback を返す。
func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
