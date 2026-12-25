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

// TestConfig_Usage は、使用量の集め方の既定と、不正な値や、同時に使えない指定を断ることを確かめる。
func TestConfig_Usage(test *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		want    Usage
		wantErr string
	}{
		{name: "省けば 5 秒ごと、7 日、証明書を確かめる", want: Usage{Interval: 5 * time.Second, Retention: 7 * 24 * time.Hour}},
		{name: "CA を指定できる", env: map[string]string{"KUBELET_CA_FILE": "/ca.crt"}, want: Usage{Interval: 5 * time.Second, Retention: 7 * 24 * time.Hour, KubeletCAFile: "/ca.crt"}},
		{name: "間隔 0 は断る", env: map[string]string{"USAGE_INTERVAL": "0s"}, wantErr: "USAGE_INTERVAL"},
		{name: "長すぎる間隔は断る", env: map[string]string{"USAGE_INTERVAL": "16s"}, wantErr: "USAGE_INTERVAL"},
		{name: "0 日は断る", env: map[string]string{"USAGE_RETENTION_DAYS": "0"}, wantErr: "USAGE_RETENTION_DAYS"},
		{name: "true と false のほかは断る", env: map[string]string{"KUBELET_INSECURE_TLS": "yes"}, wantErr: "KUBELET_INSECURE_TLS"},
		{name: "CA の指定と、確かめない設定は、同時に使えない", env: map[string]string{"KUBELET_CA_FILE": "/ca.crt", "KUBELET_INSECURE_TLS": "true"}, wantErr: "KUBELET_CA_FILE"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Setenv("DATABASE_URL", "postgres://db")
			for key, value := range testCase.env {
				test.Setenv(key, value)
			}
			cfg, err := Load()
			if testCase.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), testCase.wantErr) {
					test.Fatalf("%s の名前を出して失敗するはずが %v でした", testCase.wantErr, err)
				}
				return
			}
			if err != nil || cfg.Usage != testCase.want {
				test.Errorf("%+v のはずが %+v でした(%v)", testCase.want, cfg.Usage, err)
			}
		})
	}
}
