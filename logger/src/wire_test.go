package main

import (
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/logger/config"
	"github.com/launchs-org/shared/telemetry"
)

// TestWire_RejectsInvalidSettings は、起動の前に、鍵と保存期間と行の上限の間違いで止まることを確かめる。
// DB には接続しない前に止まるので、DB が無くても確かめられる。
func TestWire_RejectsInvalidSettings(test *testing.T) {
	valid := config.Config{
		Telemetry: telemetry.Config{}, DatabaseURL: "postgres://127.0.0.1:1/none", IngestKey: strings.Repeat("k", 32),
		MaxLineBytes: 100, RetentionDays: 7, MaintenanceInterval: time.Hour, Access: config.Access{RetentionDays: 7, LimitPerMin: 1},
	}
	cases := []struct {
		name    string
		change  func(*config.Config)
		wantErr string
	}{
		{name: "鍵が短ければ止まる", change: func(cfg *config.Config) { cfg.IngestKey = "short" }, wantErr: "LOGGER_INGEST_KEY"},
		{name: "保存期間が 0 なら止まる", change: func(cfg *config.Config) { cfg.RetentionDays = 0 }, wantErr: "LOG_RETENTION_DAYS"},
		{name: "行の上限が 0 なら止まる", change: func(cfg *config.Config) { cfg.MaxLineBytes = 0 }, wantErr: "LOG_MAX_LINE_BYTES"},
		{name: "アクセスログの保存期間が 0 なら止まる", change: func(cfg *config.Config) { cfg.Access.RetentionDays = 0 }, wantErr: "ACCESS_LOG_RETENTION_DAYS"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			cfg := valid
			testCase.change(&cfg)
			_, err := wire(test.Context(), cfg, time.Now)
			if err == nil || !strings.Contains(err.Error(), testCase.wantErr) {
				test.Fatalf("%s の名前を出して止まるはずが %v でした", testCase.wantErr, err)
			}
			if strings.Contains(err.Error(), cfg.IngestKey) && cfg.IngestKey != "" {
				test.Error("エラーに鍵の中身が入っています")
			}
		})
	}
}

// TestIsHealthcheck_Args は、healthcheck の引数だけがヘルスチェックとして扱われることを確かめる。
func TestIsHealthcheck_Args(test *testing.T) {
	if !isHealthcheck([]string{"healthcheck"}) || isHealthcheck(nil) || isHealthcheck([]string{"other"}) {
		test.Fatal("healthcheck の引数だけが true のはずです")
	}
}
