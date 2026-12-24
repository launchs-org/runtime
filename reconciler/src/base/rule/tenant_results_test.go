package rule

import "testing"

// TestTenantResults_FailedAndReset は、失敗の記録と、回ごとの初期化を確かめる。
func TestTenantResults_FailedAndReset(test *testing.T) {
	results := NewTenantResults()
	if results.Failed("a") {
		test.Error("最初は失敗していないはずです")
	}
	results.Fail("a")
	if !results.Failed("a") || results.Failed("b") {
		test.Error("a だけが失敗のはずです")
	}
	results.Reset()
	if results.Failed("a") {
		test.Error("Reset の後は失敗していないはずです")
	}
	results.FailAll()
	if !results.Failed("zzz") {
		test.Error("FailAll の後は、どの Tenant も失敗のはずです")
	}
}
