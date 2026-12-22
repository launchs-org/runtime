package config

import (
	"strings"
	"testing"
	"time"
)

// TestConfig_LoadRequiresDatabaseURL は、接続文字列が無ければ起動を止めることを確かめる。
// 秘密の値で既定値を持たせないため、無いまま動き出さないようにする(conventions.md の「設定」)。
func TestConfig_LoadRequiresDatabaseURL(test *testing.T) {
	cases := []struct {
		name        string
		databaseURL string
		wantErr     bool
	}{
		{name: "DATABASE_URL があれば読み込める", databaseURL: "postgres://db"},
		{name: "DATABASE_URL が無ければ失敗する", databaseURL: "", wantErr: true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Setenv("DATABASE_URL", testCase.databaseURL)
			test.Setenv("RECONCILE_INTERVAL", "")
			test.Setenv("INGRESS_NAMESPACE", "kube-system")
			test.Setenv("EGRESS_BLOCKED_CIDRS", "10.0.0.0/8")
			test.Setenv("LAUNCHS_API_URL", "http://runner:8080")
			test.Setenv("LAUNCHS_API_CIDRS", "10.0.0.1/32")
			test.Setenv("SECRET_ENCRYPTION_KEY", "key")

			cfg, err := Load()
			if testCase.wantErr {
				if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
					test.Fatalf("DATABASE_URL の名前を出して失敗するはずが %v でした", err)
				}
				return
			}
			if err != nil {
				test.Fatalf("読み込めるはずが %v でした", err)
			}
			if cfg.DatabaseURL != testCase.databaseURL {
				test.Errorf("環境変数の値がそのまま入るはずが %q でした", cfg.DatabaseURL)
			}
		})
	}
}

// TestConfig_LoadNetworkRules は、通信の制限に使う2つの環境変数が必須で、形が正しいことを確かめる。
// クラスタごとに値が違うので、既定値に頼って穴が開かないよう、無ければ起動を止める(dev-docs/concepts.md の「Tenant」)。
func TestConfig_LoadNetworkRules(test *testing.T) {
	cases := []struct {
		name      string
		ingressNS string
		cidrs     string
		wantErr   string // エラーの文に入るはずの環境変数の名前。空なら成功
	}{
		{name: "両方あれば読み込める", ingressNS: "ingress-nginx", cidrs: "10.42.0.0/16, 10.43.0.0/16"},
		{name: "INGRESS_NAMESPACE が無ければ失敗する", ingressNS: "", cidrs: "10.0.0.0/8", wantErr: "INGRESS_NAMESPACE"},
		{name: "EGRESS_BLOCKED_CIDRS が無ければ失敗する", ingressNS: "ns", cidrs: "", wantErr: "EGRESS_BLOCKED_CIDRS"},
		{name: "区切りの空白とカンマだけでは、無いのと同じ", ingressNS: "ns", cidrs: " , ,", wantErr: "EGRESS_BLOCKED_CIDRS"},
		{name: "範囲の形が違えば失敗する", ingressNS: "ns", cidrs: "10.0.0.0", wantErr: "EGRESS_BLOCKED_CIDRS"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Setenv("DATABASE_URL", "postgres://db")
			test.Setenv("RECONCILE_INTERVAL", "")
			test.Setenv("INGRESS_NAMESPACE", testCase.ingressNS)
			test.Setenv("EGRESS_BLOCKED_CIDRS", testCase.cidrs)
			test.Setenv("LAUNCHS_API_URL", "http://runner:8080")
			test.Setenv("LAUNCHS_API_CIDRS", "10.0.0.1/32")
			test.Setenv("SECRET_ENCRYPTION_KEY", "key")

			cfg, err := Load()
			if testCase.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), testCase.wantErr) {
					test.Fatalf("%s の名前を出して失敗するはずが %v でした", testCase.wantErr, err)
				}
				return
			}
			if err != nil {
				test.Fatalf("読み込めるはずが %v でした", err)
			}
			if cfg.Network.IngressNamespace() != testCase.ingressNS || len(cfg.Network.BlockedCIDRs()) != 3 {
				test.Errorf("2つの範囲とメタデータで 3 つのはずが %v でした", cfg.Network.BlockedCIDRs())
			}
		})
	}
}

// TestConfig_LoadSecretAndRuntime は、秘密の値の鍵が必須で既定値が無いことと、RuntimeClass は空でもよいことを確かめる。
// 鍵が無いまま動くと、秘密の値を復号できず、Workload が作れないため(conventions.md の「設定」)。
func TestConfig_LoadSecretAndRuntime(test *testing.T) {
	cases := []struct {
		name        string
		key         string
		runtime     string
		wantErr     string
		wantRuntime string
	}{
		{name: "鍵と RuntimeClass があれば読み込める", key: "key", runtime: "gvisor", wantRuntime: "gvisor"},
		{name: "RuntimeClass が空でも読み込める(隔離しない)", key: "key", runtime: ""},
		{name: "鍵が無ければ失敗する", key: "", runtime: "gvisor", wantErr: "SECRET_ENCRYPTION_KEY"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Setenv("DATABASE_URL", "postgres://db")
			test.Setenv("INGRESS_NAMESPACE", "kube-system")
			test.Setenv("EGRESS_BLOCKED_CIDRS", "10.0.0.0/8")
			test.Setenv("LAUNCHS_API_URL", "http://runner:8080")
			test.Setenv("LAUNCHS_API_CIDRS", "10.0.0.1/32")
			test.Setenv("SECRET_ENCRYPTION_KEY", testCase.key)
			test.Setenv("RUNTIME_CLASS_NAME", testCase.runtime)

			cfg, err := Load()
			if testCase.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), testCase.wantErr) {
					test.Fatalf("%s の名前を出して失敗するはずが %v でした", testCase.wantErr, err)
				}
				return
			}
			if err != nil || cfg.RuntimeClassName != testCase.wantRuntime || cfg.SecretEncryptionKey != "key" {
				test.Errorf("鍵と RuntimeClass がそのまま入るはずが %+v、%v でした", cfg, err)
			}
		})
	}
}

// setRequiredEnv は、必須の環境変数をすべて設定する。
func setRequiredEnv(test *testing.T) {
	test.Helper()
	test.Setenv("DATABASE_URL", "postgres://db")
	test.Setenv("INGRESS_NAMESPACE", "kube-system")
	test.Setenv("EGRESS_BLOCKED_CIDRS", "10.0.0.0/8")
	test.Setenv("SECRET_ENCRYPTION_KEY", "key")
	test.Setenv("MAX_PODS_PER_TENANT", "")
	test.Setenv("LAUNCHS_API_URL", "http://runner:8080")
	test.Setenv("LAUNCHS_API_CIDRS", "10.0.0.1/32")
	test.Setenv("LAUNCHS_API_NAMESPACE", "")
}

// TestConfig_MaxPodsPerTenant は、Tenant の Pod の数の上限が、既定 50 で、環境変数で変えられ、不正な値は断ることを確かめる。
func TestConfig_MaxPodsPerTenant(test *testing.T) {
	setRequiredEnv(test)
	cfg, err := Load()
	if err != nil || cfg.MaxPodsPerTenant != 50 {
		test.Fatalf("既定は 50 のはずが %d、%v でした", cfg.MaxPodsPerTenant, err)
	}
	test.Setenv("MAX_PODS_PER_TENANT", "20")
	if cfg, err = Load(); err != nil || cfg.MaxPodsPerTenant != 20 {
		test.Errorf("20 になるはずが %d、%v でした", cfg.MaxPodsPerTenant, err)
	}
	for _, raw := range []string{"0", "-1", "abc", "2147483648"} {
		test.Setenv("MAX_PODS_PER_TENANT", raw)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "MAX_PODS_PER_TENANT") {
			test.Errorf("%q は名前を出して失敗するはずが %v でした", raw, err)
		}
	}
}

// TestConfig_LoadAPIAccess は、Workload から API への行き方が必須で、形が正しいことを確かめる。
func TestConfig_LoadAPIAccess(test *testing.T) {
	for _, name := range []string{"LAUNCHS_API_URL", "LAUNCHS_API_CIDRS"} {
		for _, raw := range []string{"", "runner"} {
			test.Run(name+" が "+raw+" なら失敗する", func(test *testing.T) {
				setRequiredEnv(test)
				test.Setenv(name, raw)
				if _, err := Load(); err == nil || !strings.Contains(err.Error(), name) {
					test.Errorf("%s の名前を出して失敗するはずが %v でした", name, err)
				}
			})
		}
	}
}

// TestConfig_LoadAPINamespace は、API の宛先を、namespace か範囲の、ちょうど1つで指定することを確かめる。
func TestConfig_LoadAPINamespace(test *testing.T) {
	setRequiredEnv(test)
	test.Setenv("LAUNCHS_API_NAMESPACE", "launchs-system")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "LAUNCHS_API_NAMESPACE") {
		test.Errorf("両方を指定したら、失敗するはずが %v でした", err)
	}
	test.Setenv("LAUNCHS_API_CIDRS", "")
	cfg, err := Load()
	if err != nil || cfg.Network.API().Namespace() != "launchs-system" {
		test.Errorf("namespace だけなら読めるはずが %v でした", err)
	}
	test.Setenv("LAUNCHS_API_NAMESPACE", "a/b")
	if _, err := Load(); err == nil {
		test.Error("形の違う名前は、失敗するはずです")
	}
}

// TestConfig_LoadCleanup は、片付けの既定値と、不正な値を断ることを確かめる。
func TestConfig_LoadCleanup(test *testing.T) {
	setRequiredEnv(test)
	cfg, err := Load()
	if err != nil || cfg.CleanupInterval != time.Minute || cfg.SpecHistoryLimit != 10 || cfg.MigrationParallel != 5 {
		test.Fatalf("既定は 1 分と 10 個のはずが %v、%d、%v でした", cfg.CleanupInterval, cfg.SpecHistoryLimit, err)
	}
	for _, broken := range [][2]string{{"CLEANUP_INTERVAL", "0s"}, {"CLEANUP_INTERVAL", "x"}, {"SPEC_HISTORY_LIMIT", "0"}, {"SPEC_HISTORY_LIMIT", "x"}, {"MANIFEST_MIGRATION_PARALLEL", "0"}} {
		test.Run(broken[0]+" が "+broken[1]+" なら失敗する", func(test *testing.T) {
			test.Setenv(broken[0], broken[1])
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), broken[0]) {
				test.Errorf("名前を出して失敗するはずが %v でした", err)
			}
		})
	}
}
