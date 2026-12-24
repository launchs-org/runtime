package service

import (
	"context"
	"errors"
	"testing"

	"github.com/launchs-org/reconciler/base/rule"

	"github.com/launchs-org/reconciler/tenant/model"
)

// fakeTenantSource は、決めた Tenant を返す TenantSource の偽物。
type fakeTenantSource struct {
	tenants []model.Tenant
	err     error
}

// List は、決めた Tenant かエラーを返す。
func (fake *fakeTenantSource) List(context.Context) ([]model.Tenant, error) {
	return fake.tenants, fake.err
}

// fakeTenantCluster は、呼ばれた操作を順に記録する TenantCluster の偽物。
type fakeTenantCluster struct {
	calls  []string
	failOn string // この Tenant の ID の操作を失敗させる
}

// Apply は、呼ばれたことを記録する。
func (fake *fakeTenantCluster) Apply(_ context.Context, tenant model.Tenant, _ rule.NetworkRules) error {
	fake.calls = append(fake.calls, "apply "+tenant.ID.String())
	if tenant.ID.String() == fake.failOn {
		return errors.New("Kubernetes が断りました")
	}
	return nil
}

// Delete は、呼ばれたことを記録する。
func (fake *fakeTenantCluster) Delete(_ context.Context, tenant model.Tenant) error {
	fake.calls = append(fake.calls, "delete "+tenant.ID.String())
	return nil
}

// TestTenantStep_Run は、Tenant を作る・消す手順と、失敗の扱いを確かめる。
func TestTenantStep_Run(test *testing.T) {
	rules, err := rule.NewNetworkRules("kube-system", []string{"10.0.0.0/8"}, testAccess(test))
	if err != nil {
		test.Fatal(err)
	}
	test.Run("削除を受け付けていれば消し、そうでなければ作る", func(test *testing.T) {
		cluster := &fakeTenantCluster{}
		source := &fakeTenantSource{tenants: []model.Tenant{{ID: "a"}, {ID: "b", DeleteRequested: true}}}
		if err := NewTenantStep(source, cluster, rules, rule.NewTenantResults()).Run(test.Context()); err != nil {
			test.Fatal(err)
		}
		if len(cluster.calls) != 2 || cluster.calls[0] != "apply a" || cluster.calls[1] != "delete b" {
			test.Errorf("apply a、delete b の順のはずが %v でした", cluster.calls)
		}
	})
	test.Run("1つの Tenant が失敗しても、他の Tenant の反映を続け、失敗を返す", func(test *testing.T) {
		cluster := &fakeTenantCluster{failOn: "a"}
		source := &fakeTenantSource{tenants: []model.Tenant{{ID: "a"}, {ID: "b"}}}
		err := NewTenantStep(source, cluster, rules, rule.NewTenantResults()).Run(test.Context())
		if err == nil || len(cluster.calls) != 2 {
			test.Errorf("両方を試して失敗を返すはずが %v、%v でした", cluster.calls, err)
		}
	})
	test.Run("一覧が読めなければ、何も反映せずに失敗する", func(test *testing.T) {
		cluster := &fakeTenantCluster{}
		if err := NewTenantStep(&fakeTenantSource{err: errors.New("DB が落ちました")}, cluster, rules, rule.NewTenantResults()).Run(test.Context()); err == nil || len(cluster.calls) != 0 {
			test.Errorf("失敗して何も呼ばないはずが %v、%v でした", cluster.calls, err)
		}
	})
	test.Run("名前は tenant", func(test *testing.T) {
		if NewTenantStep(nil, nil, rules, nil).Name() != "tenant" {
			test.Error("Name は tenant のはずです")
		}
	})
}

// TestTenantStep_RunRecordsFailures は、Tenant の失敗が、WorkloadStep に渡す記録に残ることを確かめる。
func TestTenantStep_RunRecordsFailures(test *testing.T) {
	rules, err := rule.NewNetworkRules("kube-system", []string{"10.0.0.0/8"}, testAccess(test))
	if err != nil {
		test.Fatal(err)
	}
	results := rule.NewTenantResults()
	results.Fail("old")
	step := NewTenantStep(&fakeTenantSource{tenants: []model.Tenant{{ID: "a"}, {ID: "b"}}}, &fakeTenantCluster{failOn: "a"}, rules, results)
	if err := step.Run(test.Context()); err == nil {
		test.Fatal("a の失敗を返すはずです")
	}
	if !results.Failed("a") || results.Failed("b") || results.Failed("old") {
		test.Error("今回失敗した a だけが記録され、前の回の記録は消えるはずです")
	}
	listFails := NewTenantStep(&fakeTenantSource{err: errors.New("DB が落ちました")}, &fakeTenantCluster{}, rules, results)
	if err := listFails.Run(test.Context()); err == nil || !results.Failed("b") {
		test.Error("一覧を読めなければ、どの Tenant も失敗として記録するはずです")
	}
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
