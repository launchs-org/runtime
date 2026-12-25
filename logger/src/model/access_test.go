package model

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"
)

const (
	accessRoute  = "0192f3a0-0000-7000-8000-0000000000c1"
	accessTenant = "0192f3a0-0000-7000-8000-0000000000a1"
)

// rawAccess は、検証を通る1件を、change で変えて返す。
func rawAccess(change func(raw *RawAccess)) RawAccess {
	raw := RawAccess{
		Time: "2026-12-22T11:00:00.123456789Z", RouteName: "r-" + accessRoute, TenantName: "t-" + accessTenant,
		Method: "GET", Host: "app.example.com", Path: "/a/b", Status: 200, DurationNanos: 1_500_000, SentBytes: 10, Client: "203.0.113.9",
	}
	change(&raw)
	return raw
}

// TestAccessPolicy_Build は、1件の検証と、残す値を確かめる。
func TestAccessPolicy_Build(test *testing.T) {
	retention, err := NewRetention(7)
	if err != nil {
		test.Fatal(err)
	}
	cases := []struct {
		name   string
		change func(raw *RawAccess)
		hideIP bool
		err    error
		check  func(access Access) bool
	}{
		{name: "正しい1件", change: func(*RawAccess) {}, check: func(access Access) bool {
			return access.RouteID == accessRoute && access.Tenant == accessTenant && access.Status == 200 && access.Duration == 1500*time.Microsecond &&
				access.ClientIP == "203.0.113.9" && access.Time.Equal(time.Date(2026, 12, 22, 11, 0, 0, 123456000, time.UTC))
		}},
		{name: "? から後ろは残さない", change: func(raw *RawAccess) { raw.Path = "/login?token=secret?x" },
			check: func(access Access) bool { return access.Path == "/login" }},
		{name: "長すぎるパスは、文字の途中で切らない", change: func(raw *RawAccess) { raw.Path = "/" + strings.Repeat("あ", 1000) },
			check: func(access Access) bool {
				return len(access.Path) <= maxAccessTextBytes && access.Path == "/"+strings.Repeat("あ", 682)
			}},
		{name: "好きに作れるメソッドも切る", change: func(raw *RawAccess) { raw.Method = strings.Repeat("A", 100) },
			check: func(access Access) bool { return len(access.Method) == maxMethodBytes }},
		{name: "DB に入らない文字を除く", change: func(raw *RawAccess) { raw.Path = "/a\x00b" },
			check: func(access Access) bool { return access.Path == "/ab" }},
		{name: "中継の並びは、最後だけを使う", change: func(raw *RawAccess) { raw.Client = "6.6.6.6, 203.0.113.9" },
			check: func(access Access) bool { return access.ClientIP == "203.0.113.9" }},
		{name: "自分たちの中継を除く", change: func(raw *RawAccess) { raw.Client = "6.6.6.6, 203.0.113.9, 10.240.1.2, 10.240.2.3" },
			check: func(access Access) bool { return access.ClientIP == "203.0.113.9" }},
		{name: "中継しか無ければ、いちばん前", change: func(raw *RawAccess) { raw.Client = "10.240.1.2, 10.240.2.3" },
			check: func(access Access) bool { return access.ClientIP == "10.240.1.2" }},
		{name: "IPv6 に入れた IPv4 は、IPv4 にする", change: func(raw *RawAccess) { raw.Client = "::ffff:203.0.113.9" },
			check: func(access Access) bool { return access.ClientIP == "203.0.113.9" }},
		{name: "IP でない接続元は残さない", change: func(raw *RawAccess) { raw.Client = "203.0.113.9, evil" },
			check: func(access Access) bool { return access.ClientIP == "" }},
		{name: "接続元を残さない設定", change: func(*RawAccess) {}, hideIP: true,
			check: func(access Access) bool { return access.ClientIP == "" }},
		{name: "Route の名前でない", change: func(raw *RawAccess) { raw.RouteName = "dashboard" }, err: ErrUnknownRoute},
		{name: "Tenant の名前でない", change: func(raw *RawAccess) { raw.TenantName = "kube-system" }, err: ErrUnknownRoute},
		{name: "番号が無い", change: func(raw *RawAccess) { raw.Status = 0 }, err: ErrMalformed},
		{name: "負の大きさ", change: func(raw *RawAccess) { raw.SentBytes = -1 }, err: ErrMalformed},
		{name: "保存期間より古い", change: func(raw *RawAccess) { raw.Time = "2026-12-01T00:00:00Z" }, err: ErrTooOld},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			access, err := NewAccessPolicy(retention, !testCase.hideIP, []netip.Prefix{netip.MustParsePrefix("10.240.0.0/16")}).Build(rawAccess(testCase.change), testNow())
			if !errors.Is(err, testCase.err) {
				test.Fatalf("エラーは %v のはずが %v でした", testCase.err, err)
			}
			if testCase.check != nil && !testCase.check(access) {
				test.Errorf("残す値が違います: %+v", access)
			}
		})
	}
}
