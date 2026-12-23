package config

import (
	"strings"
	"testing"

	runnermodel "github.com/launchs-org/runner/model"
)

// TestConfig_LoadRequiresSecrets は、接続文字列と鍵が無ければ起動を止めることを確かめる。
// どちらも秘密の値で既定値を持たせないため、無いまま動き出さないようにする(conventions.md の「設定」)。
func TestConfig_LoadRequiresSecrets(test *testing.T) {
	cases := []struct {
		name        string
		databaseURL string
		paasAPIKey  string
		encryption  string
		wantErr     string // エラーの文に入るはずの環境変数の名前。空なら成功
	}{
		{name: "3つあれば読み込める", databaseURL: "postgres://db", paasAPIKey: "key", encryption: "enc"},
		{name: "DATABASE_URL が無ければ失敗する", databaseURL: "", paasAPIKey: "key", encryption: "enc", wantErr: "DATABASE_URL"},
		{name: "PAAS_API_KEY が無ければ失敗する", databaseURL: "postgres://db", paasAPIKey: "", encryption: "enc", wantErr: "PAAS_API_KEY"},
		{name: "SECRET_ENCRYPTION_KEY が無ければ失敗する", databaseURL: "postgres://db", paasAPIKey: "key", encryption: "", wantErr: "SECRET_ENCRYPTION_KEY"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Setenv("DATABASE_URL", testCase.databaseURL)
			test.Setenv("PAAS_API_KEY", testCase.paasAPIKey)
			test.Setenv("SECRET_ENCRYPTION_KEY", testCase.encryption)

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
			if cfg.DatabaseURL != testCase.databaseURL || cfg.PaaSAPIKey != testCase.paasAPIKey || cfg.SecretEncryptionKey != testCase.encryption {
				test.Errorf("環境変数の値がそのまま入るはずが %+v でした", cfg)
			}
		})
	}
}

// TestConfig_DefaultQuota は、Tenant の上限の既定値と、環境変数での変更、不正な値の拒否を確かめる。
func TestConfig_DefaultQuota(test *testing.T) {
	test.Setenv("DATABASE_URL", "postgres://db")
	test.Setenv("PAAS_API_KEY", "key")
	test.Setenv("SECRET_ENCRYPTION_KEY", "enc")
	test.Run("環境変数が無ければ、小さめの既定値になる", func(test *testing.T) {
		cfg, err := Load()
		if err != nil {
			test.Fatal(err)
		}
		quota := cfg.DefaultQuota
		if quota.CPUMillis != 2000 || quota.MemoryMiB != 4096 || quota.EphemeralStorageMiB != 10240 || quota.VolumeGiB != 50 || quota.Workloads != 10 {
			test.Errorf("既定値が違います: %+v", quota)
		}
	})
	test.Run("環境変数で変えられる(0 も許す)", func(test *testing.T) {
		test.Setenv("DEFAULT_QUOTA_CPU_MILLIS", "500")
		test.Setenv("DEFAULT_QUOTA_WORKLOADS", "0")
		cfg, err := Load()
		if err != nil || cfg.DefaultQuota.CPUMillis != 500 || cfg.DefaultQuota.Workloads != 0 {
			test.Errorf("500 と 0 のはずが %+v、%v でした", cfg.DefaultQuota, err)
		}
	})
	for _, raw := range []string{"abc", "-1", "2147483648"} {
		test.Run("不正な値 "+raw+" は、環境変数の名前を出して失敗する", func(test *testing.T) {
			test.Setenv("DEFAULT_QUOTA_MEMORY_MIB", raw)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), "DEFAULT_QUOTA_MEMORY_MIB") {
				test.Errorf("名前を出して失敗するはずが %v でした", err)
			}
		})
	}
}

// setRequiredEnv は、上限の確認に要る必須の環境変数を設定する。
func setRequiredEnv(test *testing.T) {
	test.Helper()
	test.Setenv("DATABASE_URL", "postgres://db")
	test.Setenv("PAAS_API_KEY", "key")
	test.Setenv("SECRET_ENCRYPTION_KEY", "enc")
}

// TestConfig_Limits は、指定できる値の上限の既定値と、環境変数での変更を確かめる。
func TestConfig_Limits(test *testing.T) {
	setRequiredEnv(test)
	test.Run("環境変数が無ければ、dev-docs/concepts.md の既定値になる", func(test *testing.T) {
		cfg, err := Load()
		if err != nil {
			test.Fatal(err)
		}
		limits := cfg.Limits
		if limits.MaxCount != 100 || limits.MaxCPUMillis != 4000 || limits.MaxMemoryMiB != 8192 || limits.MaxEphemeralStorageMiB != 10240 || limits.MaxDeployTimeoutSeconds != 3600 {
			test.Errorf("既定値が違います: %+v", limits)
		}
	})
	test.Run("環境変数で変えられる", func(test *testing.T) {
		test.Setenv("MAX_COUNT", "5")
		test.Setenv("MAX_CPU_MILLIS", "8000")
		test.Setenv("MAX_MEMORY_MIB", "16")
		test.Setenv("MAX_EPHEMERAL_STORAGE_MIB", "2")
		test.Setenv("MAX_DEPLOY_TIMEOUT_SECONDS", "30")
		cfg, err := Load()
		limits := cfg.Limits
		if err != nil || limits.MaxCount != 5 || limits.MaxCPUMillis != 8000 || limits.MaxMemoryMiB != 16 || limits.MaxEphemeralStorageMiB != 2 || limits.MaxDeployTimeoutSeconds != 30 {
			test.Errorf("変えた値のはずが %+v、%v でした", limits, err)
		}
	})
}

// TestConfig_LimitsInvalid は、上限の環境変数の不正な値(数でない、0 以下、int32 を超える)を、名前を出して断ることを確かめる。
func TestConfig_LimitsInvalid(test *testing.T) {
	setRequiredEnv(test)
	for _, key := range []string{"MAX_COUNT", "MAX_CPU_MILLIS", "MAX_MEMORY_MIB", "MAX_EPHEMERAL_STORAGE_MIB", "MAX_DEPLOY_TIMEOUT_SECONDS", "MAX_LOG_FOLLOWS", "MAX_JOB_RETRIES", "MAX_JOB_TIMEOUT_SECONDS", "MAX_VOLUME_GIB"} {
		for _, raw := range []string{"abc", "0", "-1", "2147483648"} {
			test.Run(key+" の不正な値 "+raw+" は、名前を出して失敗する", func(test *testing.T) {
				test.Setenv(key, raw)
				if _, err := Load(); err == nil || !strings.Contains(err.Error(), key) {
					test.Errorf("名前を出して失敗するはずが %v でした", err)
				}
			})
		}
	}
}

// TestConfig_ClusterDomain は、CLUSTER_DOMAIN の既定と、不正な値を名前を出して断ることを確かめる。
func TestConfig_ClusterDomain(test *testing.T) {
	setRequiredEnv(test)
	test.Setenv("CLUSTER_DOMAIN", "")
	want, err := runnermodel.NewClusterDomain("cluster.local")
	if err != nil {
		test.Fatal(err)
	}
	if cfg, err := Load(); err != nil || cfg.ClusterDomain != want {
		test.Errorf("既定は cluster.local のはずが %v、%v でした", cfg.ClusterDomain, err)
	}
	test.Setenv("CLUSTER_DOMAIN", "http://cluster.local")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "CLUSTER_DOMAIN") {
		test.Errorf("名前を出して失敗するはずが %v でした", err)
	}
}

// TestConfig_RegistryAllowedCIDRs は、REGISTRY_ALLOWED_CIDRS の既定(空)、読み込み、不正な値で起動を止めることを確かめる。
func TestConfig_RegistryAllowedCIDRs(test *testing.T) {
	cases := []struct {
		name    string
		value   string
		want    []string
		wantErr bool
	}{
		{"未設定なら空(内部のアドレスには接続しない)", "", nil, false},
		{"空白だけも空", "  ", nil, false},
		{"1つ", "10.0.0.0/8", []string{"10.0.0.0/8"}, false},
		{"カンマ区切りで複数、空白は無視", "10.0.0.0/8, fd00::/8", []string{"10.0.0.0/8", "fd00::/8"}, false},
		{"ホスト部があれば、範囲に直す", "10.1.2.3/8", []string{"10.0.0.0/8"}, false},
		{"CIDR でない値は失敗", "10.0.0.1", nil, true},
		{"読めない値は失敗", "not-a-cidr", nil, true},
		{"1つでも不正なら失敗", "10.0.0.0/8,xxx", nil, true},
		{"空の項目があれば失敗", "10.0.0.0/8,,192.168.0.0/16", nil, true},
		{"末尾のカンマは失敗", "10.0.0.0/8,", nil, true},
		{"範囲外の長さは失敗", "10.0.0.0/33", nil, true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			setRequiredEnv(test)
			test.Setenv("REGISTRY_ALLOWED_CIDRS", testCase.value)
			cfg, err := Load()
			if testCase.wantErr {
				if err == nil || !strings.Contains(err.Error(), "REGISTRY_ALLOWED_CIDRS") {
					test.Fatalf("REGISTRY_ALLOWED_CIDRS の名前を出して失敗するはずが %v でした", err)
				}
				return
			}
			if err != nil {
				test.Fatal(err)
			}
			if len(cfg.RegistryAllowedCIDRs) != len(testCase.want) {
				test.Fatalf("%v のはずが %v でした", testCase.want, cfg.RegistryAllowedCIDRs)
			}
			for index, want := range testCase.want {
				if cfg.RegistryAllowedCIDRs[index].String() != want {
					test.Errorf("%s のはずが %s でした", want, cfg.RegistryAllowedCIDRs[index])
				}
			}
		})
	}
}

// TestConfig_MemoryLimitBelowMinimum は、MAX_MEMORY_MIB が 16 未満なら起動を止めることを確かめる。
// 16 未満の上限では、どんな値も通らず、省いた項目の既定値(上限の値)でもコンテナが起動できないため。
func TestConfig_MemoryLimitBelowMinimum(test *testing.T) {
	setRequiredEnv(test)
	for raw, wantErr := range map[string]bool{"15": true, "1": true, "16": false} {
		test.Setenv("MAX_MEMORY_MIB", raw)
		_, err := Load()
		if (err != nil) != wantErr || (err != nil && !strings.Contains(err.Error(), "MAX_MEMORY_MIB")) {
			test.Errorf("MAX_MEMORY_MIB=%s の失敗が %v のはずが %v でした", raw, wantErr, err)
		}
	}
}

// TestConfig_DeployTimeoutLimitBelowMinimum は、MAX_DEPLOY_TIMEOUT_SECONDS が 30 未満なら起動を止めることを確かめる。
// 30 未満の上限では、省いた項目の既定値(上限の値)でも、必ず時間切れになるため。
func TestConfig_DeployTimeoutLimitBelowMinimum(test *testing.T) {
	setRequiredEnv(test)
	for raw, wantErr := range map[string]bool{"29": true, "1": true, "30": false} {
		test.Setenv("MAX_DEPLOY_TIMEOUT_SECONDS", raw)
		_, err := Load()
		if (err != nil) != wantErr || (err != nil && !strings.Contains(err.Error(), "MAX_DEPLOY_TIMEOUT_SECONDS")) {
			test.Errorf("MAX_DEPLOY_TIMEOUT_SECONDS=%s の失敗が %v のはずが %v でした", raw, wantErr, err)
		}
	}
}
