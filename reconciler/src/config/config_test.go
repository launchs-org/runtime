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
			test.Setenv("INGRESS_NAMESPACE", "kube-system")
			test.Setenv("EGRESS_BLOCKED_CIDRS", "10.0.0.0/8")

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

// TestConfig_LoadNetworkRules は、通信の制限に使う2つの環境変数が必須で、形が正しいことを確かめる。
// クラスタごとに値が違うので、既定値に頼って穴が開かないよう、無ければ起動を止める(dev-docs/concepts.md の「Tenant」)。
func TestConfig_LoadNetworkRules(test *testing.T) {
	cases := []struct {
		name      string
		ingressNS string
		cidrs     string
		wantErr   string // エラーの文に入るはずの環境変数の名前。空なら成功
	}{
		{name: "両方あれば読み込める", ingressNS: "ingress-nginx", cidrs: "10.42.0.0/16, 10.43.0.0/16"},
		{name: "INGRESS_NAMESPACE が無ければ失敗する", ingressNS: "", cidrs: "10.0.0.0/8", wantErr: "INGRESS_NAMESPACE"},
		{name: "EGRESS_BLOCKED_CIDRS が無ければ失敗する", ingressNS: "ns", cidrs: "", wantErr: "EGRESS_BLOCKED_CIDRS"},
		{name: "区切りの空白とカンマだけでは、無いのと同じ", ingressNS: "ns", cidrs: " , ,", wantErr: "EGRESS_BLOCKED_CIDRS"},
		{name: "範囲の形が違えば失敗する", ingressNS: "ns", cidrs: "10.0.0.0", wantErr: "EGRESS_BLOCKED_CIDRS"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Setenv("DATABASE_URL", "postgres://db")
			test.Setenv("RECONCILE_INTERVAL", "")
			test.Setenv("INGRESS_NAMESPACE", testCase.ingressNS)
			test.Setenv("EGRESS_BLOCKED_CIDRS", testCase.cidrs)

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
			if cfg.Network.IngressNamespace() != testCase.ingressNS || len(cfg.Network.BlockedCIDRs()) != 3 {
				test.Errorf("2つの範囲とメタデータで 3 つのはずが %v でした", cfg.Network.BlockedCIDRs())
			}
		})
	}
}
