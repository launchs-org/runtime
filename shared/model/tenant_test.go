package model

import "testing"

// TestTenantID_Namespace は、namespace が t- + ID になることを確かめる。
func TestTenantID_Namespace(test *testing.T) {
	cases := []struct {
		name string
		id   TenantID
		want string
	}{
		{"ID の前に t- を付ける", "0190a1b2-0000-7000-8000-000000000001", "t-0190a1b2-0000-7000-8000-000000000001"},
		{"ID が違えば namespace も違う", "abc", "t-abc"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := testCase.id.Namespace(); got != testCase.want {
				test.Errorf("namespace が %q のはずが %q でした", testCase.want, got)
			}
			if testCase.id.String() != string(testCase.id) {
				test.Error("String が ID の文字列と違います")
			}
		})
	}
}
