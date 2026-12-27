// Package config は環境変数から reconciler の設定を読み込む。
package config

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/launchs-org/reconciler/base/rule"

	"github.com/launchs-org/shared/telemetry"
)

// Config は reconciler の設定値をまとめた構造体。
type Config struct {
	Telemetry   telemetry.Config  // 監視の設定(OTLP の送り先があるか)
	DatabaseURL string            // PostgreSQL の接続文字列
	KubeContext string            // 使用する kubeconfig のコンテキスト(空なら current-context)
	Interval    time.Duration     // DB とクラスタを見比べる間隔
	Network     rule.NetworkRules // Tenant の通信の制限の決まり(塞ぐ範囲と Ingress の namespace、実行基盤の API への行き方)

	SecretEncryptionKey string // 秘密の値を復号する鍵(base64 で 32 バイト。runner と同じ値)。形は shared/secret が確かめる
	RuntimeClassName    string // 利用者のコンテナを隔離するための RuntimeClass の名前。空なら付けない
	MaxPodsPerTenant    int    // Tenant の Pod の数の上限(ResourceQuota の pods)

	StorageClassName       string // 専有の Volume のストレージクラス。空ならクラスタの既定
	SharedStorageClassName string // 共有の Volume のストレージクラス。空ならクラスタの既定
	IngressClassName       string // Route の Ingress の種類。空ならクラスタの既定

	CleanupInterval  time.Duration // DB に無いものと、古い版を片付ける間隔
	SpecHistoryLimit int           // Workload ごとに残す Spec の版の数

	MigrationParallel int // 作り方の移行で、一度に置き換える Workload の数
}

// Load は環境変数を読み込んで Config を返す。必須の値が無い場合や、値が不正な場合はエラーを返す。
func Load() (Config, error) {
	cfg := Config{
		Telemetry:   telemetry.LoadConfig("reconciler"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		KubeContext: os.Getenv("KUBE_CONTEXT"),
		// 暗号化の鍵は秘密なので既定値を持たせない
		SecretEncryptionKey: os.Getenv("SECRET_ENCRYPTION_KEY"),
		RuntimeClassName:    os.Getenv("RUNTIME_CLASS_NAME"),

		StorageClassName:       os.Getenv("STORAGE_CLASS_NAME"),
		SharedStorageClassName: os.Getenv("SHARED_STORAGE_CLASS_NAME"),
		IngressClassName:       os.Getenv("INGRESS_CLASS_NAME"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL が設定されていません")
	}
	if cfg.SecretEncryptionKey == "" {
		return Config{}, errors.New("SECRET_ENCRYPTION_KEY が設定されていません")
	}
	interval, err := time.ParseDuration(getEnv("RECONCILE_INTERVAL", "3s"))
	if err != nil || interval <= 0 {
		return Config{}, fmt.Errorf("RECONCILE_INTERVAL は 3s のような正の時間にしてください: %q", os.Getenv("RECONCILE_INTERVAL"))
	}
	cfg.Interval = interval
	network, err := loadNetworkRules()
	if err != nil {
		return Config{}, err
	}
	cfg.Network = network
	// ノードの Pod の数(既定 110)を、1つの Tenant が使い切らないための上限。小さすぎると何も動かないので、1 以上にする
	maxPods, err := strconv.Atoi(getEnv("MAX_PODS_PER_TENANT", "50"))
	if err != nil || maxPods < 1 || maxPods > math.MaxInt32 {
		return Config{}, fmt.Errorf("MAX_PODS_PER_TENANT は 1 以上の整数にしてください: %q", os.Getenv("MAX_PODS_PER_TENANT"))
	}
	cfg.MaxPodsPerTenant = maxPods
	if cfg.CleanupInterval, cfg.SpecHistoryLimit, err = loadCleanup(); err != nil {
		return Config{}, err
	}
	// 一斉に再起動しないための数なので、1 以上にする
	parallel, err := strconv.Atoi(getEnv("MANIFEST_MIGRATION_PARALLEL", "5"))
	if err != nil || parallel < 1 || parallel > 100 {
		return Config{}, fmt.Errorf("MANIFEST_MIGRATION_PARALLEL は 1 から 100 の整数にしてください: %q", os.Getenv("MANIFEST_MIGRATION_PARALLEL"))
	}
	cfg.MigrationParallel = parallel
	return cfg, nil
}

// loadCleanup は、片付けの間隔と、残す版の数を環境変数から読む。
func loadCleanup() (time.Duration, int, error) {
	interval, err := time.ParseDuration(getEnv("CLEANUP_INTERVAL", "1m"))
	if err != nil || interval <= 0 {
		return 0, 0, fmt.Errorf("CLEANUP_INTERVAL は 1m のような正の時間にしてください: %q", os.Getenv("CLEANUP_INTERVAL"))
	}
	// 1 より小さいと、一番大きい版まで消えて、次のデプロイで同じ番号が使われてしまう
	keep, err := strconv.Atoi(getEnv("SPEC_HISTORY_LIMIT", "10"))
	if err != nil || keep < 1 || keep > math.MaxInt32 {
		return 0, 0, fmt.Errorf("SPEC_HISTORY_LIMIT は 1 以上の整数にしてください: %q", os.Getenv("SPEC_HISTORY_LIMIT"))
	}
	return interval, keep, nil
}

// loadNetworkRules は、通信の制限の決まりを環境変数から読む。どれも必須で、既定値は持たせない。
// クラスタごとに値が違うので、既定値に頼ると、気づかないまま穴が開くため(dev-docs/concepts.md の「Tenant」)。
func loadNetworkRules() (rule.NetworkRules, error) {
	ingressNamespace := os.Getenv("INGRESS_NAMESPACE")
	if ingressNamespace == "" {
		return rule.NetworkRules{}, errors.New("INGRESS_NAMESPACE が設定されていません(Ingress コントローラーの namespace)")
	}
	cidrs := splitList(os.Getenv("EGRESS_BLOCKED_CIDRS"))
	if len(cidrs) == 0 {
		return rule.NetworkRules{}, errors.New("EGRESS_BLOCKED_CIDRS が設定されていません(塞ぐアドレスの範囲をカンマ区切りで)")
	}
	access, err := loadAPIAccess()
	if err != nil {
		return rule.NetworkRules{}, err
	}
	rules, err := rule.NewNetworkRules(ingressNamespace, cidrs, access)
	if err != nil {
		return rule.NetworkRules{}, fmt.Errorf("EGRESS_BLOCKED_CIDRS または INGRESS_NAMESPACE が正しくありません: %w", err)
	}
	rules, err = rules.WithAllowed(splitList(os.Getenv("EGRESS_ALLOWED_DESTINATIONS")))
	if err != nil {
		return rule.NetworkRules{}, fmt.Errorf("EGRESS_ALLOWED_DESTINATIONS が正しくありません: %w", err)
	}
	return rules, nil
}

// loadAPIAccess は、Workload から実行基盤の API への行き方を環境変数から読む。
// 宛先は、クラスタの中なら namespace、外ならアドレスの範囲。両方あると、どちらかの書き忘れや消し忘れで余計に開くので、ちょうど1つにする。
func loadAPIAccess() (rule.APIAccess, error) {
	apiURL, namespace, cidrs := os.Getenv("LAUNCHS_API_URL"), os.Getenv("LAUNCHS_API_NAMESPACE"), splitList(os.Getenv("LAUNCHS_API_CIDRS"))
	if apiURL == "" {
		return rule.APIAccess{}, errors.New("LAUNCHS_API_URL が設定されていません(Workload から見た、実行基盤の API の URL)")
	}
	if (namespace == "") == (len(cidrs) == 0) {
		return rule.APIAccess{}, errors.New("LAUNCHS_API_NAMESPACE(実行基盤がクラスタの中にあるとき)か LAUNCHS_API_CIDRS(外にあるとき)の、どちらか1つだけを設定してください")
	}
	if namespace != "" {
		access, err := rule.NewClusterAPIAccess(apiURL, namespace)
		if err != nil {
			return rule.APIAccess{}, fmt.Errorf("LAUNCHS_API_URL または LAUNCHS_API_NAMESPACE が正しくありません: %w", err)
		}
		return access, nil
	}
	access, err := rule.NewAPIAccess(apiURL, cidrs)
	if err != nil {
		return rule.APIAccess{}, fmt.Errorf("LAUNCHS_API_URL または LAUNCHS_API_CIDRS が正しくありません: %w", err)
	}
	return access, nil
}

// splitList は、カンマ区切りの一覧を読む。空白と空の項目は除く。
func splitList(raw string) []string {
	var items []string
	for _, part := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			items = append(items, trimmed)
		}
	}
	return items
}

// getEnv は環境変数の値を返す。未設定または空の場合は fallback を返す。
func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
