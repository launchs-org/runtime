package model

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TestSpec_APIPermissions は、api_permissions の決まりと、DB の形への行き来を確かめる。
func TestSpec_APIPermissions(test *testing.T) {
	many := func(count int) []PermissionInput {
		inputs := make([]PermissionInput, 0, count)
		for index := range count {
			inputs = append(inputs, PermissionInput{Action: "workload.read", Workload: fmt.Sprintf("w%d", index)})
		}
		return inputs
	}
	cases := []struct {
		name   string
		inputs []PermissionInput
		field  string // 空なら通る
	}{
		{"全部の操作", []PermissionInput{{"workload.read", "*"}, {"workload.scale", "api"}, {"workload.restart", "api"}, {"workload.logs", "*"}}, ""},
		{"省略", nil, ""},
		{"50 個", many(50), ""},
		{"51 個", many(51), "api_permissions"},
		{"知らない操作", []PermissionInput{{"workload.delete", "api"}}, "api_permissions[0].action"},
		{"操作が空", []PermissionInput{{"", "api"}}, "api_permissions[0].action"},
		{"name の誤り", []PermissionInput{{"workload.read", "api*"}}, "api_permissions[0].workload"},
		{"name が空", []PermissionInput{{"workload.read", ""}}, "api_permissions[0].workload"},
		{"重複", []PermissionInput{{"workload.read", "api"}, {"workload.read", "api"}}, "api_permissions[1]"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			input := validSpecInput()
			input.APIPermissions = testCase.inputs
			spec, err := NewSpec("", input, testLimits())
			if testCase.field != "" {
				if !hasField(problemFields(err), testCase.field) {
					test.Errorf("%s が断られるはずが %v でした", testCase.field, err)
				}
				return
			}
			if err != nil {
				test.Fatal(err)
			}
			if restored := RestorePermissions(permissionRecords(spec.APIPermissions())); !slices.Equal(restored, spec.APIPermissions()) || len(restored) != len(testCase.inputs) {
				test.Errorf("保存して戻すと同じはずが %v でした", restored)
			}
		})
	}
}

// TestSpec_SamePermissions は、並び順の違いだけなら同じ中身とみなし、対象か操作が違えば違うとみなすことを確かめる。
func TestSpec_SamePermissions(test *testing.T) {
	read, scale := Permission{rule.ActionRead, "api"}, Permission{rule.ActionScale, "api"}
	if !samePermissions([]Permission{read, scale}, []Permission{scale, read}) {
		test.Error("並び順だけの違いは同じはずです")
	}
	for _, other := range [][]Permission{nil, {read}, {read, {rule.ActionScale, "*"}}, {read, {rule.ActionLogs, "api"}}} {
		if samePermissions([]Permission{read, scale}, other) {
			test.Errorf("%v は違うはずです", other)
		}
	}
}

// TestPrincipal_Allows は、Workload の鍵でできることが、自分の Tenant の、書いた操作と対象だけなことを確かめる。
func TestPrincipal_Allows(test *testing.T) {
	const mine, other = sharedmodel.TenantID("t-1"), sharedmodel.TenantID("t-2")
	principal := NewWorkloadPrincipal(APIKeyRecord{ID: "key-1", TenantID: mine, Permissions: []sharedmodel.PermissionRecord{
		{Action: "workload.read", Workload: "*"}, {Action: "workload.scale", Workload: "api"},
	}})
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
		return NewWorkloadPrincipal(APIKeyRecord{TenantID: "t-1", Permissions: permissions})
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
