package auth

import (
	"errors"
	"slices"
	"testing"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TestPermission_Same は、並び順の違いだけなら同じ中身とみなし、対象か操作が違えば違うとみなすことを確かめる。
func TestPermission_Same(test *testing.T) {
	read, scale := Permission{rule.ActionRead, "api"}, Permission{rule.ActionScale, "api"}
	if !SamePermissions([]Permission{read, scale}, []Permission{scale, read}) {
		test.Error("並び順だけの違いは同じはずです")
	}
	for _, other := range [][]Permission{nil, {read}, {read, {rule.ActionScale, "*"}}, {read, {rule.ActionLogs, "api"}}} {
		if SamePermissions([]Permission{read, scale}, other) {
			test.Errorf("%v は違うはずです", other)
		}
	}
}

// TestPrincipal_Allows は、Workload の鍵でできることが、自分の Tenant の、書いた操作と対象だけなことを確かめる。
func TestPrincipal_Allows(test *testing.T) {
	const mine, other = sharedmodel.TenantID("t-1"), sharedmodel.TenantID("t-2")
	principal := NewWorkloadPrincipal("key-1", mine, []sharedmodel.PermissionRecord{
		{Action: "workload.read", Workload: "*"}, {Action: "workload.scale", Workload: "api"},
	})
	cases := []struct {
		name      string
		principal Principal
		action    rule.Action
		tenantID  sharedmodel.TenantID
		workload  string
		want      bool
	}{
		{"* は何でも", principal, rule.ActionRead, mine, "db", true},
		{"書いた対象", principal, rule.ActionScale, mine, "api", true},
		{"書いていない対象", principal, rule.ActionScale, mine, "api2", false},
		{"書いていない操作", principal, rule.ActionRestart, mine, "api", false},
		{"別の Tenant", principal, rule.ActionRead, other, "api", false},
		{"PaaS は何でも", NewPaaSPrincipal(), rule.ActionRestart, other, "api", true},
		{"認証していない", Principal{}, rule.ActionRead, "", "api", false},
	}
	for _, testCase := range cases {
		if got := testCase.principal.Allows(testCase.action, testCase.tenantID, testCase.workload); got != testCase.want {
			test.Errorf("%s: %v のはずが %v でした", testCase.name, testCase.want, got)
		}
	}
	if principal.IsPaaS() || principal.KeyID() != "key-1" {
		test.Error("Workload の鍵の呼び出し元のはずです")
	}
}

// TestPrincipal_ReadableNames は、一覧で読める name を確かめる。
func TestPrincipal_ReadableNames(test *testing.T) {
	withPermissions := func(permissions ...sharedmodel.PermissionRecord) Principal {
		return NewWorkloadPrincipal("", "t-1", permissions)
	}
	cases := []struct {
		name      string
		principal Principal
		tenantID  sharedmodel.TenantID
		want      []string
		forbidden bool
	}{
		{"PaaS は絞らない", NewPaaSPrincipal(), "t-2", nil, false},
		{"* は絞らない", withPermissions(sharedmodel.PermissionRecord{Action: "workload.read", Workload: "*"}), "t-1", nil, false},
		{"書いた name だけ", withPermissions(sharedmodel.PermissionRecord{Action: "workload.read", Workload: "api"}, sharedmodel.PermissionRecord{Action: "workload.scale", Workload: "db"}), "t-1", []string{"api"}, false},
		{"read が無い", withPermissions(sharedmodel.PermissionRecord{Action: "workload.scale", Workload: "*"}), "t-1", nil, true},
		{"別の Tenant", withPermissions(sharedmodel.PermissionRecord{Action: "workload.read", Workload: "*"}), "t-2", nil, true},
		{"認証していない", Principal{}, "", nil, true},
	}
	for _, testCase := range cases {
		names, err := testCase.principal.ReadableNames(testCase.tenantID)
		if !slices.Equal(names, testCase.want) || (names == nil) != (testCase.want == nil) || errors.Is(err, ErrForbidden) != testCase.forbidden {
			test.Errorf("%s: %v のはずが %v、%v でした", testCase.name, testCase.want, names, err)
		}
	}
}

// TestPrincipal_NewPaaSPrincipal は、何も設定していない呼び出し元が PaaS にならないことを確かめる。
func TestPrincipal_NewPaaSPrincipal(test *testing.T) {
	principal := NewPaaSPrincipal()
	if !principal.IsPaaS() {
		test.Error("PaaS の呼び出し元のはずが、PaaS ではありません")
	}
	if (Principal{}).IsPaaS() {
		test.Error("何も設定していない呼び出し元が PaaS になっています")
	}
}
