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
