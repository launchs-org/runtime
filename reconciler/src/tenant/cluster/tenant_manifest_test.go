package cluster

import (
	"strings"
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"
	basemanifest "github.com/launchs-org/reconciler/base/manifest"
	"github.com/launchs-org/reconciler/base/rule"

	"github.com/launchs-org/reconciler/tenant/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TestTenantManifest_Golden は、3つの manifest が正解のファイルと一致することを確かめる。
func TestTenantManifest_Golden(test *testing.T) {
	test.Run("namespace: ラベルと Pod Security の baseline", func(test *testing.T) {
		fixture.AssertGolden(test, "namespace", namespaceManifest(testTenant()))
	})
	test.Run("ResourceQuota: requests だけを使い、limits.cpu を使わない", func(test *testing.T) {
		manifest := resourceQuotaManifest(testTenant(), 50)
		fixture.AssertGolden(test, "resourcequota", manifest)
		for name := range manifest.Spec.Hard {
			if strings.HasPrefix(string(name), "limits.") {
				test.Errorf("limits は使わない決まりのはずが %s がありました", name)
			}
		}
	})
	test.Run("NetworkPolicy: 同じ namespace と Ingress だけを受け、DNS と同じ namespace とインターネットだけへ出る", func(test *testing.T) {
		fixture.AssertGolden(test, "networkpolicy", networkPolicyManifest(testTenant(), testRules(test)))
	})
}

// TestTenantManifest_Labels は、すべての manifest に、実行基盤の印と Tenant の ID のラベルが付くことを確かめる。
func TestTenantManifest_Labels(test *testing.T) {
	tenant := testTenant()
	for name, labels := range map[string]map[string]string{
		"namespace":     namespaceManifest(tenant).Labels,
		"resourcequota": resourceQuotaManifest(tenant, 50).Labels,
		"networkpolicy": networkPolicyManifest(tenant, testRules(test)).Labels,
	} {
		if labels[sharedmodel.LabelManagedBy] != "runner" || labels[sharedmodel.LabelTenantID] != tenant.ID.String() {
			test.Errorf("%s にラベルが足りません: %v", name, labels)
		}
	}
	if namespaceManifest(tenant).Labels["pod-security.kubernetes.io/enforce"] != "baseline" {
		test.Error("namespace に Pod Security の baseline が付くはずです")
	}
}

// TestManifest_Hash は、同じ入力なら同じハッシュ、違う入力なら違うハッシュになることを確かめる。
func TestManifest_Hash(test *testing.T) {
	hashOf := func(tenant model.Tenant) string {
		hash, err := basemanifest.Hash(resourceQuotaManifest(tenant, 50))
		if err != nil {
			test.Fatal(err)
		}
		return hash
	}
	base := testTenant()
	if hashOf(base) != hashOf(testTenant()) {
		test.Error("同じ入力なら同じハッシュのはずです")
	}
	changed := testTenant()
	changed.Quota = sharedmodel.Quota{CPUMillis: 1, MemoryMiB: 4096, EphemeralStorageMiB: 10240, VolumeGiB: 50, Workloads: 10}
	if hashOf(base) == hashOf(changed) {
		test.Error("上限を変えたらハッシュも変わるはずです")
	}
	// 塞ぐ範囲を書く順番が違っても、同じ決まりなら同じハッシュ
	rulesA, _ := rule.NewNetworkRules("ns", []string{"10.0.0.0/8", "172.16.0.0/12"}, testAccess(test))
	rulesB, _ := rule.NewNetworkRules("ns", []string{"172.16.0.0/12", "10.0.0.0/8"}, testAccess(test))
	hashA, _ := basemanifest.Hash(networkPolicyManifest(base, rulesA))
	hashB, _ := basemanifest.Hash(networkPolicyManifest(base, rulesB))
	if hashA != hashB {
		test.Error("範囲の書く順番でハッシュが変わらないはずです")
	}
}

// TestTenantManifest_AllowedDestinations は、追加の宛先が、namespace と TCP のポートを絞った出口になることと、
// 指定が無ければ出口が増えないことを確かめる。
func TestTenantManifest_AllowedDestinations(test *testing.T) {
	plain := networkPolicyManifest(testTenant(), testRules(test))
	rules, err := testRules(test).WithAllowed([]string{"zot:5000"})
	if err != nil {
		test.Fatal(err)
	}
	allowed := networkPolicyManifest(testTenant(), rules)
	if len(allowed.Spec.Egress) != len(plain.Spec.Egress)+1 {
		test.Fatalf("出口が 1 つ増えるはずが %d から %d", len(plain.Spec.Egress), len(allowed.Spec.Egress))
	}
	added := allowed.Spec.Egress[len(allowed.Spec.Egress)-1]
	if len(added.To) != 1 || added.To[0].NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] != "zot" ||
		len(added.Ports) != 1 || added.Ports[0].Port.IntValue() != 5000 {
		test.Errorf("zot の 5000 番だけのはずが %+v", added)
	}
}
