// Package config は環境変数から migrate の設定を読み込む。
package config

import (
	"errors"
	"os"
)

// Config は migrate の設定値をまとめた構造体。
type Config struct {
	DatabaseURL string // PostgreSQL の接続文字列
	KubeContext string // 使用する kubeconfig のコンテキスト(空なら current-context)
}

// Load は環境変数を読み込んで Config を返す。必須の値が無ければエラーを返す。
func Load() (Config, error) {
	cfg := Config{
		// 接続情報にはパスワードを含むので既定値は持たせない
		DatabaseURL: os.Getenv("DATABASE_URL"),
		KubeContext: os.Getenv("KUBE_CONTEXT"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL が設定されていません")
	}
	return cfg, nil
}
