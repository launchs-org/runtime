package config

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// setRequired は、必須の環境変数を入れ、任意の環境変数を空にする。
func setRequired(test *testing.T) {
	test.Helper()
	test.Setenv("DATABASE_URL", "postgres://db")
	test.Setenv("LOGGER_INGEST_KEY", strings.Repeat("k", 32))
	for _, key := range []string{"ADDR", "LOG_MAX_LINE_BYTES", "LOG_RETENTION_DAYS", "LOGGER_MAINTENANCE_INTERVAL",
		"ACCESS_LOG_RETENTION_DAYS", "ACCESS_LOG_LIMIT_PER_MINUTE", "ACCESS_LOG_CLIENT_IP", "ACCESS_LOG_PROXY_CIDRS"} {
		test.Setenv(key, "")
	}
}

// TestConfig_LoadRequired は、秘密の値(接続文字列と鍵)が無ければ起動を止めることを確かめる。
// 秘密の値には既定値を持たせないため(conventions.md の「設定」)。
func TestConfig_LoadRequired(test *testing.T) {
	cases := []struct {
		name    string
		key     string
		wantErr string
	}{
		{name: "DATABASE_URL が無ければ失敗する", key: "DATABASE_URL", wantErr: "DATABASE_URL"},
		{name: "LOGGER_INGEST_KEY が無ければ失敗する", key: "LOGGER_INGEST_KEY", wantErr: "LOGGER_INGEST_KEY"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			setRequired(test)
			test.Setenv(testCase.key, "")
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), testCase.wantErr) {
				test.Fatalf("%s の名前を出して失敗するはずが %v でした", testCase.wantErr, err)
			}
		})
	}
}

// TestConfig_LoadDefaults は、任意の値の既定が仕様(行 64KiB、保存 7 日、片付け 10 分)どおりであることを確かめる。
func TestConfig_LoadDefaults(test *testing.T) {
	setRequired(test)
	cfg, err := Load()
	if err != nil {
		test.Fatal(err)
	}
	if cfg.MaxLineBytes != 65536 || cfg.RetentionDays != 7 || cfg.MaintenanceInterval != 10*time.Minute {
		test.Errorf("既定値が違います: %+v", cfg)
	}
}

// TestConfig_LoadInvalid は、数や時間として読めない値を断ることを確かめる。
func TestConfig_LoadInvalid(test *testing.T) {
	cases := []struct {
		name  string
		key   string
		value string
	}{
		{name: "行の上限が 0 なら断る", key: "LOG_MAX_LINE_BYTES", value: "0"},
		{name: "行の上限が数でなければ断る", key: "LOG_MAX_LINE_BYTES", value: "abc"},
		{name: "保存期間が 0 なら断る", key: "LOG_RETENTION_DAYS", value: "0"},
		{name: "アクセスログの保存期間が 0 なら断る", key: "ACCESS_LOG_RETENTION_DAYS", value: "0"},
		{name: "アクセスログの上限が 0 なら断る", key: "ACCESS_LOG_LIMIT_PER_MINUTE", value: "0"},
		{name: "接続元を残すかが真偽でなければ断る", key: "ACCESS_LOG_CLIENT_IP", value: "はい"},
		{name: "中継の範囲が読めなければ断る", key: "ACCESS_LOG_PROXY_CIDRS", value: "10.0.0.0"},
		{name: "片付けの間隔が負なら断る", key: "LOGGER_MAINTENANCE_INTERVAL", value: "-1h"},
		{name: "片付けの間隔が時間でなければ断る", key: "LOGGER_MAINTENANCE_INTERVAL", value: "毎日"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			setRequired(test)
			test.Setenv(testCase.key, testCase.value)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), testCase.key) {
				test.Fatalf("%s の名前を出して失敗するはずが %v でした", testCase.key, err)
			}
		})
	}
}

// TestConfig_LoadAccess は、アクセスログの既定値と、接続元を残さない設定を確かめる。
func TestConfig_LoadAccess(test *testing.T) {
	setRequired(test)
	cfg, err := Load()
	if err != nil || !reflect.DeepEqual(cfg.Access, Access{RetentionDays: 7, KeepClientIP: true, LimitPerMin: 6000}) {
		test.Errorf("既定は 7 日、接続元を残す、1 分 6000 件のはずが %+v %v でした", cfg.Access, err)
	}
	test.Setenv("ACCESS_LOG_CLIENT_IP", "false")
	test.Setenv("ACCESS_LOG_PROXY_CIDRS", "10.240.0.0/16, 192.0.2.1/32")
	if cfg, err = Load(); err != nil || cfg.Access.KeepClientIP || len(cfg.Access.Proxies) != 2 {
		test.Errorf("接続元を残さないはずが %+v %v でした", cfg.Access, err)
	}
}
