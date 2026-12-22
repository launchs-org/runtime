package service

import (
	"strings"
	"testing"

	sharedmodel "github.com/launchs-org/shared/model"
)

// TestAuthService_Authenticate は、同じ鍵だけが通ることを確かめる。
func TestAuthService_Authenticate(test *testing.T) {
	key, err := sharedmodel.NewSharedKey("LOGGER_INGEST_KEY", strings.Repeat("k", 32))
	if err != nil {
		test.Fatal(err)
	}
	svc := NewAuthService(key)
	if !svc.Authenticate(strings.Repeat("k", 32)) {
		test.Error("同じ鍵が通りません")
	}
	for _, token := range []string{"", strings.Repeat("k", 31), strings.Repeat("x", 32)} {
		if svc.Authenticate(token) {
			test.Errorf("違う鍵 %q が通りました", token)
		}
	}
}
