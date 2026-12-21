package config

import (
	"strings"
	"testing"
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
