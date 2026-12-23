// Package config は環境変数から runner の設定を読み込む。
package config

import (
	"errors"
	"fmt"
	"math"
	"net/netip"
	"os"
	"strconv"
	"strings"

	runnermodel "github.com/launchs-org/runner/model"
	"github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/telemetry"
)

// Config は runner の設定値をまとめた構造体。
type Config struct {
	Telemetry    telemetry.Config // 監視の設定(OTLP の送り先があるか)
	Addr         string           // HTTP サーバーの待ち受けアドレス(例: 127.0.0.1:8080)
	DatabaseURL  string           // PostgreSQL の接続文字列
	KubeContext  string           // 使用する kubeconfig のコンテキスト(空なら current-context)
	PaaSAPIKey   string           // PaaS の鍵。実行基盤の API のすべての操作ができる
	DefaultQuota model.Quota      // Tenant の上限を省かれたときの既定値

	SecretEncryptionKey string             // 秘密の値を暗号化する鍵(base64 で 32 バイト)。runner と reconciler で同じ値にする
	Limits              runnermodel.Limits // PaaS が指定できる値の上限(MAX_*)

	// RegistryAllowedCIDRs は、レジストリへの接続を、公開のアドレスでなくても許す範囲(REGISTRY_ALLOWED_CIDRS)。
	// 既定は空で、内部のアドレスには接続しない。
	RegistryAllowedCIDRs []netip.Prefix

	// ClusterDomain は、クラスタの中の DNS のドメイン(CLUSTER_DOMAIN)。internal_address に使う。
	ClusterDomain runnermodel.ClusterDomain

	// MaxLogFollows は、この runner で同時にできるログの追尾の数(MAX_LOG_FOLLOWS)。
	MaxLogFollows int

	// WorkloadKeyRate と WorkloadKeyBurst は、Workload の鍵1つが、1 秒に呼べる回数と、一度に呼べる回数。
	WorkloadKeyRate  int
	WorkloadKeyBurst int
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
		// 暗号化の鍵も秘密なので既定値を持たせない。形(base64 で 32 バイト)は shared/secret が確かめる
		SecretEncryptionKey: os.Getenv("SECRET_ENCRYPTION_KEY"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL が設定されていません")
	}
	if cfg.PaaSAPIKey == "" {
		return Config{}, errors.New("PAAS_API_KEY が設定されていません")
	}
	if cfg.SecretEncryptionKey == "" {
		return Config{}, errors.New("SECRET_ENCRYPTION_KEY が設定されていません")
	}
	limits, err := loadLimits()
	if err != nil {
		return Config{}, err
	}
	cfg.Limits = limits
	quota, err := loadDefaultQuota()
	if err != nil {
		return Config{}, err
	}
	cfg.DefaultQuota = quota
	allowed, err := ParseCIDRs("REGISTRY_ALLOWED_CIDRS", os.Getenv("REGISTRY_ALLOWED_CIDRS"))
	if err != nil {
		return Config{}, err
	}
	cfg.RegistryAllowedCIDRs = allowed
	if cfg.ClusterDomain, err = runnermodel.NewClusterDomain(getEnv("CLUSTER_DOMAIN", "cluster.local")); err != nil {
		return Config{}, fmt.Errorf("CLUSTER_DOMAIN: %w", err)
	}
	follows, err := positiveInt("MAX_LOG_FOLLOWS", 200)
	if err != nil {
		return Config{}, err
	}
	cfg.MaxLogFollows = follows
	if cfg.WorkloadKeyRate, err = positiveInt("WORKLOAD_KEY_RATE_LIMIT", 5); err != nil {
		return Config{}, err
	}
	if cfg.WorkloadKeyBurst, err = positiveInt("WORKLOAD_KEY_RATE_BURST", 10); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// ParseCIDRs は、カンマ区切りの CIDR の一覧を読む。空なら何も無い。
// 読めない項目(空の項目も含む)があれば、設定の間違いに気づけるよう、起動を止めるエラーにする。
func ParseCIDRs(key, raw string) ([]netip.Prefix, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var prefixes []netip.Prefix
	for _, item := range strings.Split(raw, ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(item))
		if err != nil {
			return nil, fmt.Errorf("%s は、カンマ区切りの CIDR にしてください(例: 10.0.0.0/8): %q", key, item)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes, nil
}

// loadDefaultQuota は、Tenant の上限の既定値を環境変数から読む。
// 既定値は、小さなクラスタでも収まる大きさにする。足りなければ PaaS が作成時に指定するか、環境変数で上げる。
func loadDefaultQuota() (model.Quota, error) {
	var quota model.Quota
	items := []struct {
		key      string
		fallback int
		target   *int
	}{
		{"DEFAULT_QUOTA_CPU_MILLIS", 2000, &quota.CPUMillis},
		{"DEFAULT_QUOTA_MEMORY_MIB", 4096, &quota.MemoryMiB},
		{"DEFAULT_QUOTA_EPHEMERAL_STORAGE_MIB", 10240, &quota.EphemeralStorageMiB},
		{"DEFAULT_QUOTA_VOLUME_GIB", 50, &quota.VolumeGiB},
		{"DEFAULT_QUOTA_WORKLOADS", 10, &quota.Workloads},
	}
	for _, item := range items {
		value := item.fallback
		if raw := os.Getenv(item.key); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 0 || parsed > math.MaxInt32 {
				return model.Quota{}, fmt.Errorf("%s は 0 以上 2147483647 以下の整数にしてください: %q", item.key, raw)
			}
			value = parsed
		}
		*item.target = value
	}
	return quota, nil
}

// loadLimits は、PaaS が指定できる値の上限を環境変数から読む(dev-docs/concepts.md の「指定できる値の上限」)。
// 小さなクラスタでも安全な値を既定にし、足りなければ環境変数で上げる。0 以下は、何も指定できなくなるので断る。
func loadLimits() (runnermodel.Limits, error) {
	var limits runnermodel.Limits
	items := []struct {
		key      string
		fallback int
		target   *int
	}{
		{"MAX_COUNT", 100, &limits.MaxCount},
		{"MAX_CPU_MILLIS", 4000, &limits.MaxCPUMillis},
		{"MAX_MEMORY_MIB", 8192, &limits.MaxMemoryMiB},
		{"MAX_EPHEMERAL_STORAGE_MIB", 10240, &limits.MaxEphemeralStorageMiB},
		{"MAX_DEPLOY_TIMEOUT_SECONDS", 3600, &limits.MaxDeployTimeoutSeconds},
		{"MAX_JOB_RETRIES", 10, &limits.MaxJobRetries},
		{"MAX_JOB_TIMEOUT_SECONDS", 86400, &limits.MaxJobTimeoutSeconds},
		{"MAX_VOLUME_GIB", 1000, &limits.MaxVolumeGiB},
	}
	for _, item := range items {
		value, err := positiveInt(item.key, item.fallback)
		if err != nil {
			return runnermodel.Limits{}, err
		}
		*item.target = value
	}
	// メモリの下限より小さい上限では、どんな値も通らず、省いた項目の既定値(上限の値)でもコンテナが起動できない
	if limits.MaxMemoryMiB < runnermodel.MinMemoryMiB {
		return runnermodel.Limits{}, fmt.Errorf("MAX_MEMORY_MIB は %d 以上にしてください(これより小さいとコンテナが起動できません): %d", runnermodel.MinMemoryMiB, limits.MaxMemoryMiB)
	}
	// deploy_timeout_seconds の下限より小さい上限では、省いた項目の既定値(上限の値)でも、必ず時間切れになる
	if limits.MaxDeployTimeoutSeconds < model.MinDeployTimeoutSeconds {
		return runnermodel.Limits{}, fmt.Errorf("MAX_DEPLOY_TIMEOUT_SECONDS は %d 以上にしてください(これより小さいと、正しい版でも時間切れになります): %d",
			model.MinDeployTimeoutSeconds, limits.MaxDeployTimeoutSeconds)
	}
	return limits, nil
}

// positiveInt は、1 以上の整数の環境変数を読む。未設定なら fallback。
func positiveInt(key string, fallback int) (int, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 1 || parsed > math.MaxInt32 {
		return 0, fmt.Errorf("%s は 1 以上 2147483647 以下の整数にしてください: %q", key, raw)
	}
	return parsed, nil
}

// getEnv は環境変数の値を返す。未設定または空の場合は fallback を返す。
func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
