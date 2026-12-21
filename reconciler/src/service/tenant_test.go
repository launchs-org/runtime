package service

import (
	"context"
	"errors"
	"testing"

	"github.com/launchs-org/reconciler/model"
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
func (fake *fakeTenantCluster) Apply(_ context.Context, tenant model.Tenant, _ model.NetworkRules) error {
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
	rules, err := model.NewNetworkRules("kube-system", []string{"10.0.0.0/8"})
	if err != nil {
		test.Fatal(err)
	}
	test.Run("削除を受け付けていれば消し、そうでなければ作る", func(test *testing.T) {
		cluster := &fakeTenantCluster{}
		source := &fakeTenantSource{tenants: []model.Tenant{{ID: "a"}, {ID: "b", DeleteRequested: true}}}
		if err := NewTenantStep(source, cluster, rules).Run(test.Context()); err != nil {
			test.Fatal(err)
		}
		if len(cluster.calls) != 2 || cluster.calls[0] != "apply a" || cluster.calls[1] != "delete b" {
			test.Errorf("apply a、delete b の順のはずが %v でした", cluster.calls)
		}
	})
	test.Run("1つの Tenant が失敗しても、他の Tenant の反映を続け、失敗を返す", func(test *testing.T) {
		cluster := &fakeTenantCluster{failOn: "a"}
		source := &fakeTenantSource{tenants: []model.Tenant{{ID: "a"}, {ID: "b"}}}
		err := NewTenantStep(source, cluster, rules).Run(test.Context())
		if err == nil || len(cluster.calls) != 2 {
			test.Errorf("両方を試して失敗を返すはずが %v、%v でした", cluster.calls, err)
		}
	})
	test.Run("一覧が読めなければ、何も反映せずに失敗する", func(test *testing.T) {
		cluster := &fakeTenantCluster{}
		if err := NewTenantStep(&fakeTenantSource{err: errors.New("DB が落ちました")}, cluster, rules).Run(test.Context()); err == nil || len(cluster.calls) != 0 {
			test.Errorf("失敗して何も呼ばないはずが %v、%v でした", cluster.calls, err)
		}
	})
	test.Run("名前は tenant", func(test *testing.T) {
		if NewTenantStep(nil, nil, rules).Name() != "tenant" {
			test.Error("Name は tenant のはずです")
		}
	})
}
