package cluster

import (
	"os"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// assertGolden は、manifest を YAML にして、正解のファイル(testdata)と比べる。
// 作り方を変えると、正解のファイルも変わるので、変更が差分として見える。
func assertGolden(test *testing.T, name string, manifest any) {
	test.Helper()
	got, err := yaml.Marshal(manifest)
	if err != nil {
		test.Fatal(err)
	}
	want, err := os.ReadFile("testdata/" + name + ".yaml") //nolint:gosec // name はテストの中の固定の文字列で、外からの入力ではない
	if err != nil {
		test.Fatal(err)
	}
	if string(got) != string(want) {
		test.Errorf("%s が正解のファイルと違います。\n得られた YAML:\n%s", name, got)
	}
}

// TestTenantManifest_Golden は、3つの manifest が正解のファイルと一致することを確かめる。
func TestTenantManifest_Golden(test *testing.T) {
	test.Run("namespace: ラベルと Pod Security の baseline", func(test *testing.T) {
		assertGolden(test, "namespace", namespaceManifest(testTenant()))
	})
	test.Run("ResourceQuota: requests だけを使い、limits.cpu を使わない", func(test *testing.T) {
		manifest := resourceQuotaManifest(testTenant(), 50)
		assertGolden(test, "resourcequota", manifest)
		for name := range manifest.Spec.Hard {
			if strings.HasPrefix(string(name), "limits.") {
				test.Errorf("limits は使わない決まりのはずが %s がありました", name)
			}
		}
	})
	test.Run("NetworkPolicy: 同じ namespace と Ingress だけを受け、DNS と同じ namespace とインターネットだけへ出る", func(test *testing.T) {
		assertGolden(test, "networkpolicy", networkPolicyManifest(testTenant(), testRules(test)))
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
		hash, err := manifestHash(resourceQuotaManifest(tenant, 50))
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
	rulesA, _ := model.NewNetworkRules("ns", []string{"10.0.0.0/8", "172.16.0.0/12"}, testAccess(test))
	rulesB, _ := model.NewNetworkRules("ns", []string{"172.16.0.0/12", "10.0.0.0/8"}, testAccess(test))
	hashA, _ := manifestHash(networkPolicyManifest(base, rulesA))
	hashB, _ := manifestHash(networkPolicyManifest(base, rulesB))
	if hashA != hashB {
		test.Error("範囲の書く順番でハッシュが変わらないはずです")
	}
}
