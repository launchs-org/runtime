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

// maxUsageInterval は、使用量を見に行く間隔の上限。長いと、30 秒ごとのグラフに値の無い所ができ、5 分を超えると何も書けなくなる。
const maxUsageInterval = 15 * time.Second

// Config は watcher の設定値をまとめた構造体。
type Config struct {
	Telemetry   telemetry.Config // 監視の設定(OTLP の送り先があるか)
	DatabaseURL string           // PostgreSQL の接続文字列
	KubeContext string           // 使用する kubeconfig のコンテキスト(空なら current-context)
	Interval    time.Duration    // クラスタの状態を読んで DB に書き戻す間隔
	// HistoryRetention は、状態の履歴と、終わった Instance の記録を残す期間
	HistoryRetention time.Duration
	Usage            Usage // 使用量の集め方
}

// Usage は、CPU とメモリの使用量の集め方の設定。
type Usage struct {
	Interval  time.Duration // 使用量を見に行く間隔
	Retention time.Duration // 1 分ごとのまとめを残す期間
	// KubeletCAFile は、kubelet の証明書を確かめる CA のファイル(空なら、API サーバーと同じ CA)
	KubeletCAFile string
	// KubeletInsecureTLS は、kubelet の証明書を確かめない(検証用のクラスタだけ)
	KubeletInsecureTLS bool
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
	var err error
	if cfg.Interval, err = getInterval("WATCH_INTERVAL", "3s"); err != nil {
		return Config{}, err
	}
	if cfg.HistoryRetention, err = getRetention("EVENT_RETENTION_DAYS", "30"); err != nil {
		return Config{}, err
	}
	if cfg.Usage, err = loadUsage(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// loadUsage は、使用量の集め方の設定を読む。
func loadUsage() (Usage, error) {
	usage := Usage{KubeletCAFile: os.Getenv("KUBELET_CA_FILE")}
	var err error
	if usage.Interval, err = getInterval("USAGE_INTERVAL", "5s"); err != nil {
		return Usage{}, err
	}
	if usage.Interval > maxUsageInterval {
		return Usage{}, fmt.Errorf("USAGE_INTERVAL は %s 以下にしてください: %q", maxUsageInterval, os.Getenv("USAGE_INTERVAL"))
	}
	if usage.Retention, err = getRetention("USAGE_RETENTION_DAYS", "7"); err != nil {
		return Usage{}, err
	}
	if usage.KubeletInsecureTLS, err = strconv.ParseBool(getEnv("KUBELET_INSECURE_TLS", "false")); err != nil {
		return Usage{}, fmt.Errorf("KUBELET_INSECURE_TLS は true か false にしてください: %q", os.Getenv("KUBELET_INSECURE_TLS"))
	}
	if usage.KubeletInsecureTLS && usage.KubeletCAFile != "" {
		return Usage{}, errors.New("KUBELET_CA_FILE と KUBELET_INSECURE_TLS=true は、同時に指定できません")
	}
	return usage, nil
}

// getInterval は、環境変数の正の時間を読む。
func getInterval(key, fallback string) (time.Duration, error) {
	interval, err := time.ParseDuration(getEnv(key, fallback))
	if err != nil || interval <= 0 {
		return 0, fmt.Errorf("%s は %s のような正の時間にしてください: %q", key, fallback, os.Getenv(key))
	}
	return interval, nil
}

// getRetention は、環境変数の、残す日数を読む。
func getRetention(key, fallback string) (time.Duration, error) {
	days, err := strconv.Atoi(getEnv(key, fallback))
	if err != nil || days < 1 || days > maxRetentionDays {
		return 0, fmt.Errorf("%s は 1 以上 %d 以下の整数にしてください: %q", key, maxRetentionDays, os.Getenv(key))
	}
	return time.Duration(days) * 24 * time.Hour, nil
}

// getEnv は環境変数の値を返す。未設定または空の場合は fallback を返す。
func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
