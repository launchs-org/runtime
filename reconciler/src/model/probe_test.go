package model

import (
	"errors"
	"reflect"
	"testing"

	sharedmodel "github.com/launchs-org/shared/model"
)

// probeRecord は、確認のテストに使う、ポート web(http の 80)と dns(udp の 53)を持つ行を作る。
func probeRecord(health *sharedmodel.HealthCheckRecord, ports ...sharedmodel.PortRecord) WorkloadRecord {
	return WorkloadRecord{
		ID: "0190a1b2-0000-7000-8000-0000000000aa", TenantID: "t", Name: "web", Count: 1, SpecVersion: 1, RestartGen: 4,
		Spec: &SpecRecord{ImageDigest: "x@sha256:1", Ports: ports, HealthCheck: health},
	}
}

// webPort は http の 80 のポート、dnsPort は udp の 53 のポート。
func webPort() sharedmodel.PortRecord {
	return sharedmodel.PortRecord{Name: "web", Port: 80, Protocol: "http"}
}
func dnsPort() sharedmodel.PortRecord {
	return sharedmodel.PortRecord{Name: "dns", Port: 53, Protocol: "udp"}
}

// TestWorkloadRecord_RestoreProbes は、実際に使う readiness と liveness の決め方(省いたときの確認、番号への置き換え、ポートが無いとき)を確かめる。
func TestWorkloadRecord_RestoreProbes(test *testing.T) {
	test.Run("省いた readiness は、番号が一番小さい TCP のポートへの接続になり、liveness は無い", func(test *testing.T) {
		workload, err := probeRecord(nil, dnsPort(), webPort(), sharedmodel.PortRecord{Name: "admin", Port: 9000, Protocol: "tcp"}).Restore()
		if err != nil {
			test.Fatal(err)
		}
		readiness := workload.Spec.Readiness
		if readiness == nil || readiness.Type != "tcp" || readiness.Port != 80 || readiness.PeriodSeconds != 10 || readiness.TimeoutSeconds != 1 ||
			readiness.FailureThreshold != 3 || workload.Spec.Liveness != nil {
			test.Errorf("tcp の 80、既定の間隔のはずが %+v、liveness %+v でした", readiness, workload.Spec.Liveness)
		}
	})
	test.Run("ポートの並び順が違っても、同じ確認になる", func(test *testing.T) {
		admin := sharedmodel.PortRecord{Name: "admin", Port: 9000, Protocol: "tcp"}
		left, _ := probeRecord(nil, webPort(), admin).Restore()
		right, _ := probeRecord(nil, admin, webPort()).Restore()
		if !reflect.DeepEqual(left.Spec.Readiness, right.Spec.Readiness) {
			test.Error("並び順だけが違えば、同じ確認のはずです")
		}
	})
}

// TestWorkloadRecord_RestoreProbesExplicit は、書かれた確認の変換と、指すポートが無いときの失敗を確かめる。
func TestWorkloadRecord_RestoreProbesExplicit(test *testing.T) {
	test.Run("ポートが無い、または udp だけなら、readiness は無い", func(test *testing.T) {
		for _, ports := range [][]sharedmodel.PortRecord{nil, {dnsPort()}} {
			workload, err := probeRecord(nil, ports...).Restore()
			if err != nil || workload.Spec.Readiness != nil {
				test.Errorf("確かめないはずが %v、%+v でした", err, workload.Spec.Readiness)
			}
		}
	})
	test.Run("書かれた確認は、ポートの name が番号になる", func(test *testing.T) {
		health := &sharedmodel.HealthCheckRecord{
			Readiness: &sharedmodel.ProbeRecord{Type: "http", Port: "web", Path: "/r", InitialDelaySeconds: 3, PeriodSeconds: 5, TimeoutSeconds: 2, FailureThreshold: 4},
			Liveness:  &sharedmodel.ProbeRecord{Type: "command", Command: []string{"true"}, PeriodSeconds: 10, TimeoutSeconds: 1, FailureThreshold: 3},
		}
		workload, err := probeRecord(health, webPort()).Restore()
		if err != nil {
			test.Fatal(err)
		}
		readiness, liveness := workload.Spec.Readiness, workload.Spec.Liveness
		if readiness.Port != 80 || readiness.Path != "/r" || readiness.InitialDelaySeconds != 3 || liveness.Type != "command" || liveness.Command[0] != "true" || liveness.Port != 0 {
			test.Errorf("http の 80 と command のはずが %+v、%+v でした", readiness, liveness)
		}
		if workload.RestartGeneration != 4 {
			test.Errorf("再起動の回数が渡るはずが %d でした", workload.RestartGeneration)
		}
	})
	test.Run("確認が指すポートが無い、または udp なら失敗する(DB が壊れているとき)", func(test *testing.T) {
		for name, health := range map[string]*sharedmodel.HealthCheckRecord{
			"readiness が無いポート": {Readiness: &sharedmodel.ProbeRecord{Type: "tcp", Port: "none"}},
			"liveness が udp":   {Liveness: &sharedmodel.ProbeRecord{Type: "tcp", Port: "dns"}},
		} {
			if _, err := probeRecord(health, webPort(), dnsPort()).Restore(); !errors.Is(err, ErrProbePortMissing) {
				test.Errorf("%s: ErrProbePortMissing のはずが %v でした", name, err)
			}
		}
	})
}
