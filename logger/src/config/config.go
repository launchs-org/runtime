// Package config は環境変数から logger の設定を読み込む。
package config

import (
	"errors"
	"fmt"
	"math"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/launchs-org/shared/telemetry"
)

// Config は logger の設定値をまとめた構造体。
type Config struct {
	Telemetry           telemetry.Config // 監視の設定(OTLP の送り先があるか)
	Addr                string           // HTTP サーバーの待ち受けアドレス
	DatabaseURL         string           // PostgreSQL の接続文字列
	IngestKey           string           // 受け取りの鍵(LOGGER_INGEST_KEY)。Fluent Bit が Authorization で送る
	MaxLineBytes        int              // 1行の長さの上限(LOG_MAX_LINE_BYTES)
	RetentionDays       int              // ログの保存期間(LOG_RETENTION_DAYS)
	Access              Access           // アクセスログの設定
	MaintenanceInterval time.Duration    // パーティションと古いログの片付けの間隔(LOGGER_MAINTENANCE_INTERVAL)
}

// Access は、アクセスログの設定。
type Access struct {
	Proxies       []netip.Prefix // 入口の前に置いた、自分たちの中継の範囲(ACCESS_LOG_PROXY_CIDRS)
	RetentionDays int            // 保存期間(ACCESS_LOG_RETENTION_DAYS)
	KeepClientIP  bool           // 接続元の IP を残すか(ACCESS_LOG_CLIENT_IP)
	LimitPerMin   int            // 1 つの Route が 1 分に残せる数(ACCESS_LOG_LIMIT_PER_MINUTE)
}

// Load は環境変数を読み込んで Config を返す。必須の値が無い場合や、値が不正な場合はエラーを返す。
// 値の中身の決まり(鍵の長さ、保存期間の下限)は model で確かめる。
func Load() (Config, error) {
	cfg := Config{
		Telemetry: telemetry.LoadConfig("logger"),
		// 既定はローカルからのみ受け付ける(コンテナでは compose が 0.0.0.0 を渡す)
		Addr: getEnv("ADDR", "127.0.0.1:8081"),
		// 接続情報と鍵は秘密なので既定値は持たせない
		DatabaseURL: os.Getenv("DATABASE_URL"),
		IngestKey:   os.Getenv("LOGGER_INGEST_KEY"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL が設定されていません")
	}
	if cfg.IngestKey == "" {
		return Config{}, errors.New("LOGGER_INGEST_KEY が設定されていません")
	}
	var err error
	if cfg.MaxLineBytes, err = positiveInt("LOG_MAX_LINE_BYTES", 65536); err != nil {
		return Config{}, err
	}
	if cfg.RetentionDays, err = positiveInt("LOG_RETENTION_DAYS", 7); err != nil {
		return Config{}, err
	}
	if cfg.Access, err = loadAccess(); err != nil {
		return Config{}, err
	}
	// 既定は 10 分。消した Tenant のログを 1 時間以内に消す約束を、消した直後の回を逃しても、1 回失敗しても守るため
	interval, err := time.ParseDuration(getEnv("LOGGER_MAINTENANCE_INTERVAL", "10m"))
	if err != nil || interval <= 0 {
		return Config{}, fmt.Errorf("LOGGER_MAINTENANCE_INTERVAL は 1h のような正の時間にしてください: %q", os.Getenv("LOGGER_MAINTENANCE_INTERVAL"))
	}
	cfg.MaintenanceInterval = interval
	return cfg, nil
}

// loadAccess は、アクセスログの設定を読む。
func loadAccess() (Access, error) {
	var access Access
	var err error
	if access.RetentionDays, err = positiveInt("ACCESS_LOG_RETENTION_DAYS", 7); err != nil {
		return Access{}, err
	}
	if access.LimitPerMin, err = positiveInt("ACCESS_LOG_LIMIT_PER_MINUTE", 6000); err != nil {
		return Access{}, err
	}
	if access.KeepClientIP, err = strconv.ParseBool(getEnv("ACCESS_LOG_CLIENT_IP", "true")); err != nil {
		return Access{}, fmt.Errorf("ACCESS_LOG_CLIENT_IP は true か false にしてください: %q", os.Getenv("ACCESS_LOG_CLIENT_IP"))
	}
	for _, text := range strings.Split(os.Getenv("ACCESS_LOG_PROXY_CIDRS"), ",") {
		if text = strings.TrimSpace(text); text == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(text)
		if err != nil {
			return Access{}, fmt.Errorf("ACCESS_LOG_PROXY_CIDRS は 10.0.0.0/16 のような範囲をカンマで区切ってください: %q", text)
		}
		access.Proxies = append(access.Proxies, prefix)
	}
	return access, nil
}

// positiveInt は、1 以上の整数の環境変数を読む。無ければ fallback を返す。
func positiveInt(key string, fallback int) (int, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 || value > math.MaxInt32 {
		return 0, fmt.Errorf("%s は 1 以上 2147483647 以下の整数にしてください: %q", key, raw)
	}
	return value, nil
}

// getEnv は環境変数の値を返す。未設定または空の場合は fallback を返す。
func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
