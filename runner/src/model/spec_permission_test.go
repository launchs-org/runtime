package model

import (
	"testing"

	"github.com/launchs-org/runner/base/auth"
)

// TestSpec_APIPermissions は、api_permissions を Spec が持ち、誤りを項目の場所と一緒に返すことを確かめる(細かい決まりは base/auth のテスト)。
func TestSpec_APIPermissions(test *testing.T) {
	input := validSpecInput()
	input.APIPermissions = []auth.PermissionInput{{Action: "workload.read", Workload: "*"}}
	spec, err := NewSpec("", input, testLimits())
	if err != nil {
		test.Fatal(err)
	}
	if permissions := spec.APIPermissions(); len(permissions) != 1 || permissions[0].Workload() != "*" {
		test.Errorf("渡した権限を持つはずが %v でした", permissions)
	}
	input.APIPermissions = []auth.PermissionInput{{Action: "workload.delete", Workload: "api"}}
	if _, err := NewSpec("", input, testLimits()); !hasField(problemFields(err), "api_permissions[0].action") {
		test.Errorf("api_permissions[0].action が断られるはずが %v でした", err)
	}
}
