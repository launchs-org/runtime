package model

import "testing"

// testAccess は、テストの、実行基盤の API への行き方。
func testAccess(test *testing.T) APIAccess {
	test.Helper()
	access, err := NewAPIAccess("http://172.28.0.60:8080", []string{"172.28.0.60/32"})
	if err != nil {
		test.Fatal(err)
	}
	return access
}

// TestAPIAccess_New は、URL のポートの決まりと、形の違うものを断ることを確かめる。
func TestAPIAccess_New(test *testing.T) {
	cases := []struct {
		name, url string
		cidrs     []string
		wantPort  int // 0 なら失敗
	}{
		{name: "ポートつき", url: "http://runner:8080", cidrs: []string{"10.0.0.1/32"}, wantPort: 8080},
		{name: "http の既定は 80", url: "http://runner", cidrs: []string{"10.0.0.1/32"}, wantPort: 80},
		{name: "https の既定は 443", url: "https://runner", cidrs: []string{"10.0.0.1/32"}, wantPort: 443},
		{name: "ポートが範囲の外", url: "http://runner:70000", cidrs: []string{"10.0.0.1/32"}},
		{name: "http でない", url: "runner:8080", cidrs: []string{"10.0.0.1/32"}},
		{name: "名前が無い", url: "http://:8080", cidrs: []string{"10.0.0.1/32"}},
		{name: "範囲が無い", url: "http://runner"},
		{name: "メタデータを含む範囲", url: "http://runner", cidrs: []string{"169.254.0.0/16"}},
		{name: "全部のアドレス", url: "http://runner", cidrs: []string{"0.0.0.0/0"}},
		{name: "IPv6 の全部のアドレス", url: "http://runner", cidrs: []string{"::/0"}},
		{name: "範囲の形が違う", url: "http://runner", cidrs: []string{"10.0.0.1"}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			access, err := NewAPIAccess(testCase.url, testCase.cidrs)
			if (err != nil) != (testCase.wantPort == 0) || access.Port() != testCase.wantPort {
				test.Fatalf("ポートが %d のはずが %d、%v でした", testCase.wantPort, access.Port(), err)
			}
			if err == nil && (access.URL() != testCase.url || len(access.CIDRs()) != 1) {
				test.Errorf("値がそのまま入るはずが %+v でした", access)
			}
		})
	}
	for namespace, valid := range map[string]bool{"launchs-system": true, "": false, "Launchs": false, "a/b": false} {
		access, err := NewClusterAPIAccess("http://runner:8080", namespace)
		if (err == nil) != valid || (valid && (access.Namespace() != namespace || access.Port() != 8080 || len(access.CIDRs()) != 0)) {
			test.Errorf("namespace %q が正しいかは %v のはずが %+v、%v でした", namespace, valid, access, err)
		}
	}
	if _, err := NewNetworkRules("ns", []string{"10.0.0.0/8"}, APIAccess{}); err == nil {
		test.Error("API への範囲が無ければ、通信の決まりを作らないはずです")
	}
}
