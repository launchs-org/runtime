package cluster

import (
	"testing"

	"github.com/launchs-org/reconciler/base/rule"

	"github.com/launchs-org/reconciler/tenant/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// testTenant は、manifest のテストに使う、決まった Tenant。
func testTenant() model.Tenant {
	return model.Tenant{
		ID: "0190a1b2-0000-7000-8000-000000000001",
		Quota: sharedmodel.Quota{
			CPUMillis: 2000, MemoryMiB: 4096, EphemeralStorageMiB: 10240, VolumeGiB: 50, Workloads: 10,
		},
	}
}

// testRules は、manifest のテストに使う、決まった通信の制限の決まり。IPv4 と IPv6 の両方を含む。
func testRules(test *testing.T) rule.NetworkRules {
	test.Helper()
	rules, err := rule.NewNetworkRules("kube-system", []string{"10.42.0.0/16", "10.43.0.0/16", "172.28.0.0/16", "fd00::/8"}, testAccess(test))
	if err != nil {
		test.Fatal(err)
	}
	return rules
}

// testAccess は、テストの、実行基盤の API への行き方。
func testAccess(test *testing.T) rule.APIAccess {
	test.Helper()
	access, err := rule.NewAPIAccess("http://172.28.0.60:8080", []string{"172.28.0.60/32"})
	if err != nil {
		test.Fatal(err)
	}
	return access
}
