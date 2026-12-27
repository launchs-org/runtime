package model

import (
	"testing"

	sharedmodel "github.com/launchs-org/shared/model"
)

// TestSpec_Profile は、profile が job だけで使え、知らない値を断ることを確かめる。
func TestSpec_Profile(test *testing.T) {
	cases := []struct {
		name     string
		raw      string
		kind     sharedmodel.WorkloadType
		want     sharedmodel.Profile
		problems int
	}{
		{"指定なし", "", sharedmodel.WorkloadTypeLongRunning, sharedmodel.ProfileNone, 0},
		{"job の rootless_build", "rootless_build", sharedmodel.WorkloadTypeJob, sharedmodel.ProfileRootlessBuild, 0},
		{"long_running では使えない", "rootless_build", sharedmodel.WorkloadTypeLongRunning, sharedmodel.ProfileNone, 1},
		{"知らない値", "privileged", sharedmodel.WorkloadTypeJob, sharedmodel.ProfileNone, 1},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			list := &problemList{}
			got := newProfile(list, "spec.profile", testCase.raw, testCase.kind)
			if got != testCase.want || list.Len() != testCase.problems {
				test.Errorf("%q と指摘 %d 件のはずが %q と %d 件", testCase.want, testCase.problems, got, list.Len())
			}
		})
	}
}
