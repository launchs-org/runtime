package model

import (
	"testing"

	"github.com/launchs-org/reconciler/base/rule"
)

// TestVolume_Action は、Tenant の削除中は何もせず、削除は Tenant が ready でなくても行い、反映は ready になってから行うことを確かめる。
func TestVolume_Action(test *testing.T) {
	cases := []struct {
		name string
		row  Volume
		want rule.Action
	}{
		{"Tenant が ready", Volume{TenantReady: true}, rule.ActionApply},
		{"Tenant がまだ ready でない", Volume{}, rule.ActionSkip},
		{"ready でなくても削除はする", Volume{DeleteRequested: true}, rule.ActionDelete},
		{"Tenant ごと消える", Volume{TenantReady: true, TenantDeleting: true, DeleteRequested: true}, rule.ActionSkip},
	}
	for _, testCase := range cases {
		if got := testCase.row.Action(); got != testCase.want {
			test.Errorf("%s: %v のはずが %v でした", testCase.name, testCase.want, got)
		}
	}
	if got := (Volume{TenantID: "abc"}).Namespace(); got != "t-abc" {
		test.Errorf("t-abc のはずが %s でした", got)
	}
}
