package auth

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/launchs-org/runner/base/rule"
)

// TestPermission_New は、api_permissions の決まりと、DB の形への行き来を確かめる。
func TestPermission_New(test *testing.T) {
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
			var list rule.Problems
			permissions := NewPermissions(&list, "api_permissions", testCase.inputs)
			if testCase.field != "" {
				var invalid *rule.InputError
				if !errors.As(list.Err(), &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Field != testCase.field {
					test.Errorf("%s だけが断られるはずが %v でした", testCase.field, list.Err())
				}
				return
			}
			if err := list.Err(); err != nil {
				test.Fatal(err)
			}
			if restored := RestorePermissions(PermissionRecords(permissions)); !slices.Equal(restored, permissions) || len(restored) != len(testCase.inputs) {
				test.Errorf("保存して戻すと同じはずが %v でした", restored)
			}
		})
	}
}
