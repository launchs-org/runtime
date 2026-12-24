// Package fixture は、reconciler のテストの土台(正解の YAML との比べ方、偽物の Kubernetes の読み方、DB の行)を持つ。テストだけが使う。
package fixture

import (
	"context"
	"os"
	"testing"

	"k8s.io/client-go/kubernetes/fake"
	"sigs.k8s.io/yaml"

	"github.com/launchs-org/reconciler/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TenantID は、manifest のテストに使う、決まった Tenant の ID。
const TenantID = sharedmodel.TenantID("0190a1b2-0000-7000-8000-000000000001")

// AssertGolden は、manifest を YAML にして、正解のファイル(testdata)と比べる。
// 作り方を変えると、正解のファイルも変わるので、変更が差分として見える。
func AssertGolden(test *testing.T, name string, manifest any) {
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

// ActionNames は、偽物が受けた操作を「動詞 種類」の並びにする(get は除く)。
func ActionNames(clientset *fake.Clientset) []string {
	var names []string
	for _, action := range clientset.Actions() {
		if action.GetVerb() != "get" {
			names = append(names, action.GetVerb()+" "+action.GetResource().Resource)
		}
	}
	return names
}

// Guard は、決まった答えを返す CreateGuard を作る。
func Guard(wanted bool, err error) rule.CreateGuard {
	return func(context.Context) (bool, error) { return wanted, err }
}

// AlwaysWanted は、作ってよいと答える CreateGuard。
func AlwaysWanted(context.Context) (bool, error) { return true, nil }
