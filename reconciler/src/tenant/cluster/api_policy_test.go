package cluster

import (
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	"github.com/launchs-org/reconciler/base/rule"
)

// TestAPIPolicyManifest_Golden は、API への通信の許可の形を確かめる。
func TestAPIPolicyManifest_Golden(test *testing.T) {
	fixture.AssertGolden(test, "networkpolicy-api", apiPolicyManifest(testTenant(), testRules(test).API()))
	inCluster, err := rule.NewClusterAPIAccess("http://runner.launchs-system.svc.cluster.local:8080", "launchs-system")
	if err != nil {
		test.Fatal(err)
	}
	fixture.AssertGolden(test, "networkpolicy-api-cluster", apiPolicyManifest(testTenant(), inCluster))
}
