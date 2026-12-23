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
			test.Setenv("WATCH_INTERVAL", "")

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

// TestConfig_HistoryRetention は、履歴を残す日数の既定と、不正な値を名前を出して断ることを確かめる。
func TestConfig_HistoryRetention(test *testing.T) {
	test.Setenv("DATABASE_URL", "postgres://db")
	cases := []struct {
		name  string
		value string
		want  time.Duration // 0 なら失敗
	}{
		{"省けば 30 日", "", 30 * 24 * time.Hour},
		{"日数を変えられる", "7", 7 * 24 * time.Hour},
		{"0 は断る", "0", 0},
		{"大きすぎる値は断る", "3651", 0},
		{"数でなければ断る", "x", 0},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Setenv("EVENT_RETENTION_DAYS", testCase.value)
			cfg, err := Load()
			if testCase.want == 0 {
				if err == nil || !strings.Contains(err.Error(), "EVENT_RETENTION_DAYS") {
					test.Fatalf("名前を出して失敗するはずが %v でした", err)
				}
				return
			}
			if err != nil || cfg.HistoryRetention != testCase.want {
				test.Errorf("%v のはずが %v、%v でした", testCase.want, cfg.HistoryRetention, err)
			}
		})
	}
}
