package config

import (
	"strings"
	"testing"
)

// TestConfig_LoadRequiresSecrets は、接続文字列と鍵が無ければ起動を止めることを確かめる。
// どちらも秘密の値で既定値を持たせないため、無いまま動き出さないようにする(conventions.md の「設定」)。
func TestConfig_LoadRequiresSecrets(test *testing.T) {
	cases := []struct {
		name        string
		databaseURL string
		paasAPIKey  string
		wantErr     string // エラーの文に入るはずの環境変数の名前。空なら成功
	}{
		{name: "両方あれば読み込める", databaseURL: "postgres://db", paasAPIKey: "key"},
		{name: "DATABASE_URL が無ければ失敗する", databaseURL: "", paasAPIKey: "key", wantErr: "DATABASE_URL"},
		{name: "PAAS_API_KEY が無ければ失敗する", databaseURL: "postgres://db", paasAPIKey: "", wantErr: "PAAS_API_KEY"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Setenv("DATABASE_URL", testCase.databaseURL)
			test.Setenv("PAAS_API_KEY", testCase.paasAPIKey)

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
			if cfg.DatabaseURL != testCase.databaseURL || cfg.PaaSAPIKey != testCase.paasAPIKey {
				test.Errorf("環境変数の値がそのまま入るはずが %+v でした", cfg)
			}
		})
	}
}

// TestConfig_DefaultQuota は、Tenant の上限の既定値と、環境変数での変更、不正な値の拒否を確かめる。
func TestConfig_DefaultQuota(test *testing.T) {
	test.Setenv("DATABASE_URL", "postgres://db")
	test.Setenv("PAAS_API_KEY", "key")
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
