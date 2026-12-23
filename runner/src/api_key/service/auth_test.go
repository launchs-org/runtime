package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/launchs-org/runner/api_key/model"
	"github.com/launchs-org/runner/base/auth"
)

func TestAuthService_Authenticate(test *testing.T) {
	secret := strings.Repeat("p", 40)
	key, err := model.NewPaaSKey(secret)
	if err != nil {
		test.Fatal(err)
	}
	svc := NewAuthService(key, nil, nil)
	ctx := context.Background()

	principal, err := svc.Authenticate(ctx, secret)
	if err != nil || !principal.IsPaaS() {
		test.Fatalf("PaaS の鍵なら PaaS として通るはずが %+v, %v でした", principal, err)
	}
	for _, token := range []string{"", "wrong", strings.Repeat("p", 39)} {
		if _, err := svc.Authenticate(ctx, token); !errors.Is(err, auth.ErrUnauthorized) {
			test.Errorf("鍵 %q は ErrUnauthorized のはずが %v でした", token, err)
		}
	}
}
