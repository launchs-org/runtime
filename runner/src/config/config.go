// Package config は環境変数から runner の設定を読み込む。
package config

import "os"

// Config は runner の設定値をまとめた構造体。
type Config struct {
	Addr        string // HTTP サーバーの待ち受けアドレス(例: 127.0.0.1:8080)
	Namespace   string // 操作対象の Kubernetes の namespace
	KubeContext string // 使用する kubeconfig のコンテキスト(空なら current-context)
}

// Load は環境変数を読み込んで Config を返す。
// 今は必須の値が無いのでエラーにならないが、今後の追加に備えて error を返す形にしている。
func Load() (Config, error) {
	return Config{
		// API の認証がまだ無いので、デフォルトはローカルからのみ受け付ける
		Addr:        getEnv("ADDR", "127.0.0.1:8080"),
		Namespace:   getEnv("K8S_NAMESPACE", "default"),
		KubeContext: os.Getenv("KUBE_CONTEXT"),
	}, nil
}

// getEnv は環境変数の値を返す。未設定または空の場合は fallback を返す。
func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
