package auth

import (
	"context"
	"testing"
)

// TestPrincipal_Context は、入れた呼び出し元が取り出せ、入れていなければ何もできないことを確かめる。
func TestPrincipal_Context(test *testing.T) {
	if !PrincipalFrom(WithPrincipal(context.Background(), NewPaaSPrincipal())).IsPaaS() {
		test.Error("入れた PaaS の呼び出し元が取り出せるはず")
	}
	empty := PrincipalFrom(context.Background())
	if _, err := empty.ReadableNames("tenant"); empty.IsPaaS() || err == nil {
		test.Errorf("入れていなければ何もできないはずが %v でした", err)
	}
}
