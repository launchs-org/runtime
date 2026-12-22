package model

import "testing"

// TestProbeRecord_EffectiveReadiness は、readiness を省いたとき、番号が一番小さい http か tcp のポートへの TCP 接続になり、
// 並び順に左右されず、udp だけ、ポート無しでは確かめないことを確かめる。
func TestProbeRecord_EffectiveReadiness(test *testing.T) {
	cases := []struct {
		name   string
		health *HealthCheckRecord
		ports  []PortRecord
		want   string // 空なら nil
	}{
		{"ポートが無ければ確かめない", nil, nil, ""},
		{"udp だけなら確かめない", nil, []PortRecord{{Name: "dns", Port: 53, Protocol: "udp"}}, ""},
		{"番号が一番小さい TCP のポート", nil, []PortRecord{{Name: "b", Port: 90, Protocol: "tcp"}, {Name: "a", Port: 80, Protocol: "http"}}, "a"},
		{"並び順が逆でも同じ", nil, []PortRecord{{Name: "a", Port: 80, Protocol: "http"}, {Name: "b", Port: 90, Protocol: "tcp"}}, "a"},
		{"udp の方が番号が小さくても TCP を選ぶ", nil, []PortRecord{{Name: "dns", Port: 53, Protocol: "udp"}, {Name: "web", Port: 80, Protocol: "http"}}, "web"},
		{"liveness だけ書いても、readiness は省いたまま", &HealthCheckRecord{Liveness: &ProbeRecord{Type: ProbeTypeTCP, Port: "x"}}, []PortRecord{{Name: "web", Port: 80, Protocol: "http"}}, "web"},
		{"書かれていれば、そのまま使う", &HealthCheckRecord{Readiness: &ProbeRecord{Type: ProbeTypeHTTP, Port: "x", Path: "/"}}, []PortRecord{{Name: "web", Port: 80, Protocol: "http"}}, "x"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			got := EffectiveReadiness(testCase.health, testCase.ports)
			if (got == nil) != (testCase.want == "") || (got != nil && got.Port != testCase.want) {
				test.Errorf("ポート %q のはずが %+v でした", testCase.want, got)
			}
			if got != nil && testCase.health == nil && (got.Type != ProbeTypeTCP || got.PeriodSeconds != 10 || got.TimeoutSeconds != 1 || got.FailureThreshold != 3) {
				test.Errorf("省いたときは TCP 接続で、既定の間隔、待ち、回数のはずが %+v でした", got)
			}
		})
	}
}

// TestReasonCode_Order は、理由の並び順に、すべての code が1回ずつ入っていることを確かめる。
func TestReasonCode_Order(test *testing.T) {
	seen := map[string]bool{}
	for _, code := range ReasonOrder() {
		if seen[code] {
			test.Errorf("%s が2回あります", code)
		}
		seen[code] = true
	}
	if len(seen) != 12 {
		test.Errorf("12 個のはずが %d 個でした", len(seen))
	}
}
