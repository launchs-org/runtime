package model

import (
	"errors"
	"testing"

	"github.com/launchs-org/runner/base/rule"
)

// TestTenantRoom_Admit は、Workload の数の上限と、削除中の Tenant への拒否を確かめる。
func TestTenantRoom_Admit(test *testing.T) {
	cases := []struct {
		name     string
		room     TenantRoom
		existing int
		want     error
	}{
		{"上限の手前なら作れる", TenantRoom{MaxWorkloads: 3}, 2, nil},
		{"上限ちょうどなら断る", TenantRoom{MaxWorkloads: 3}, 3, ErrQuotaExceeded},
		{"上限が 0 ならどれも断る", TenantRoom{}, 0, ErrQuotaExceeded},
		{"削除中の Tenant には作れない", TenantRoom{MaxWorkloads: 3, Deleting: true}, 0, rule.ErrTenantDeleting},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if err := testCase.room.Admit(testCase.existing); !errors.Is(err, testCase.want) {
				test.Errorf("%v のはずが %v でした", testCase.want, err)
			}
		})
	}
}
