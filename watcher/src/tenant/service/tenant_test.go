package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/tenant/model"
)

// fakeTenantStore は、読んだ Tenant を返し、書き込みを記録する TenantStore の偽物。
type fakeTenantStore struct {
	tenants []model.Tenant
	listErr error
	writes  []string
}

// List は、決めた Tenant かエラーを返す。
func (fake *fakeTenantStore) List(context.Context, ...sharedmodel.TenantID) ([]model.Tenant, error) {
	return fake.tenants, fake.listErr
}

// UpdateStatus は、書いた状態を記録する。
func (fake *fakeTenantStore) UpdateStatus(_ context.Context, id sharedmodel.TenantID, state model.TenantState) error {
	fake.writes = append(fake.writes, "status "+id.String()+" "+state.Status)
	return nil
}

// Delete は、消した行を記録する。
func (fake *fakeTenantStore) Delete(_ context.Context, id sharedmodel.TenantID) error {
	fake.writes = append(fake.writes, "delete "+id.String())
	return nil
}

// fakeTenantObserver は、Tenant ごとに決めた様子を返す TenantObserver の偽物。
type fakeTenantObserver struct {
	observations map[sharedmodel.TenantID]model.TenantObservation
	failOn       sharedmodel.TenantID
}

// Observe は、決めた様子かエラーを返す。
func (fake *fakeTenantObserver) Observe(_ context.Context, tenant model.Tenant) (model.TenantObservation, error) {
	if tenant.ID == fake.failOn {
		return model.TenantObservation{}, errors.New("Kubernetes に届きません")
	}
	return fake.observations[tenant.ID], nil
}

// stringPointer は、テストで値を指す文字列のポインターを作る。
func stringPointer(value string) *string { return &value }

// allThere は、3つともそろっている様子を返す。
func allThere() model.TenantObservation {
	return model.TenantObservation{NamespaceExists: true, QuotaExists: true, PolicyExists: true}
}

// TestTenantStep_Run は、状態の書き戻しと、行の削除の手順を確かめる。
func TestTenantStep_Run(test *testing.T) {
	cases := []struct {
		name        string
		tenant      model.Tenant
		observation model.TenantObservation
		wantWrites  string
	}{
		{"そろっていて、まだ見ていなければ ready を書く", model.Tenant{ID: "a"}, allThere(), "status a ready"},
		{"そろっていなければ creating を書く", model.Tenant{ID: "a"}, model.TenantObservation{NamespaceExists: true}, "status a creating"},
		{"DB の状態と同じなら書かない", model.Tenant{ID: "a", Status: stringPointer("ready")}, allThere(), ""},
		{"削除を受け付けていて、namespace が消え終わっていれば、行を消す", model.Tenant{ID: "a", DeleteRequested: true}, model.TenantObservation{}, "delete a"},
		{"削除を受け付けていて、namespace が残っていれば、何も書かない", model.Tenant{ID: "a", DeleteRequested: true}, allThere(), ""},
		{"削除の指示が無いのに namespace が無い行は、消さずに creating のまま", model.Tenant{ID: "a", Status: stringPointer("creating"), Reason: stringPointer("Tenant の領域がまだありません")}, model.TenantObservation{}, ""},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			store := &fakeTenantStore{tenants: []model.Tenant{testCase.tenant}}
			observer := &fakeTenantObserver{observations: map[sharedmodel.TenantID]model.TenantObservation{"a": testCase.observation}}
			if err := NewTenantStep(store, observer).Run(test.Context()); err != nil {
				test.Fatal(err)
			}
			if got := strings.Join(store.writes, ","); got != testCase.wantWrites {
				test.Errorf("書き込みが %q のはずが %q でした", testCase.wantWrites, got)
			}
		})
	}
}

// TestTenantStep_RunFailures は、失敗しても他の Tenant を止めないことを確かめる。
func TestTenantStep_RunFailures(test *testing.T) {
	test.Run("1つの Tenant が失敗しても、他は続け、失敗を返す", func(test *testing.T) {
		store := &fakeTenantStore{tenants: []model.Tenant{{ID: "a"}, {ID: "b"}}}
		observer := &fakeTenantObserver{failOn: "a", observations: map[sharedmodel.TenantID]model.TenantObservation{"b": allThere()}}
		err := NewTenantStep(store, observer).Run(test.Context())
		if err == nil || strings.Join(store.writes, ",") != "status b ready" {
			test.Errorf("a は失敗し、b は書くはずが %v、%v でした", err, store.writes)
		}
	})
	test.Run("一覧が読めなければ、失敗する", func(test *testing.T) {
		store := &fakeTenantStore{listErr: errors.New("DB が落ちました")}
		if err := NewTenantStep(store, &fakeTenantObserver{}).Run(test.Context()); err == nil {
			test.Error("失敗するはずです")
		}
	})
	test.Run("名前は tenant", func(test *testing.T) {
		if NewTenantStep(nil, nil).Name() != "tenant" {
			test.Error("Name は tenant のはずです")
		}
	})
}
