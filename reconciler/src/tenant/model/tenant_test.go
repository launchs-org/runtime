package model

import "testing"

// TestTenant_Namespace は、namespace が ID から作られることを確かめる。
func TestTenant_Namespace(test *testing.T) {
	if got := (Tenant{ID: "abc"}).Namespace(); got != "t-abc" {
		test.Errorf("t-abc のはずが %s でした", got)
	}
}
