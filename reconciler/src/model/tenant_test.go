package model

import (
	"strings"
	"testing"
)

// TestNetworkRules_New は、通信の制限の決まりの検証を確かめる。
func TestNetworkRules_New(test *testing.T) {
	cases := []struct {
		name      string
		ingressNS string
		cidrs     []string
		wantErr   bool
		want      []string
	}{
		{"指定した範囲に、メタデータが加わる", "kube-system", []string{"10.42.0.0/16", "10.43.0.0/16"}, false, []string{"10.42.0.0/16", "10.43.0.0/16", "169.254.169.254/32"}},
		{"メタデータを指定しても重複しない", "kube-system", []string{"169.254.169.254/32"}, false, []string{"169.254.169.254/32"}},
		{"同じ範囲の重複は1つにまとめ、並び順は決まる", "ns", []string{"10.43.0.0/16", "10.42.0.0/16", "10.42.0.0/16"}, false, []string{"10.42.0.0/16", "10.43.0.0/16", "169.254.169.254/32"}},
		{"ホスト部が残った書き方は、正規の形にそろえる", "ns", []string{"10.1.2.3/8"}, false, []string{"10.0.0.0/8", "169.254.169.254/32"}},
		{"IPv6 も通る", "ns", []string{"fd00::/8"}, false, []string{"169.254.169.254/32", "fd00::/8"}},
		{"範囲が1つも無ければ断る", "ns", nil, true, nil},
		{"範囲の形が違えば断る", "ns", []string{"10.0.0.0"}, true, nil},
		{"Ingress の namespace が空なら断る", "", []string{"10.0.0.0/8"}, true, nil},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			rules, err := NewNetworkRules(testCase.ingressNS, testCase.cidrs, testAccess(test))
			if (err != nil) != testCase.wantErr {
				test.Fatalf("エラーの有無が違います: %v", err)
			}
			if testCase.wantErr {
				return
			}
			var got []string
			for _, prefix := range rules.BlockedCIDRs() {
				got = append(got, prefix.String())
			}
			if strings.Join(got, ",") != strings.Join(testCase.want, ",") {
				test.Errorf("%v のはずが %v でした", testCase.want, got)
			}
			if rules.IngressNamespace() != testCase.ingressNS {
				test.Errorf("Ingress の namespace が違います: %s", rules.IngressNamespace())
			}
		})
	}
}

// TestTenant_Namespace は、namespace が ID から作られることを確かめる。
func TestTenant_Namespace(test *testing.T) {
	if got := (Tenant{ID: "abc"}).Namespace(); got != "t-abc" {
		test.Errorf("t-abc のはずが %s でした", got)
	}
}
