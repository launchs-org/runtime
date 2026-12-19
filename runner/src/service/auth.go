// Package service は runner の手順を組み立てる。値の決まりは model に置く。
package service

import (
	"context"

	"github.com/launchs-org/runner/model"
)

// AuthService は API に送られた鍵を確かめ、呼び出し元(Principal)を返す。
// 今は PaaS の鍵だけ。Workload の鍵(DB のハッシュと比べる)は段階 8 で足す。
type AuthService struct {
	paasKey model.PaaSKey
}

// NewAuthService は AuthService を作る。
func NewAuthService(paasKey model.PaaSKey) *AuthService {
	return &AuthService{paasKey: paasKey}
}

// Authenticate は鍵を確かめる。正しくなければ model.ErrUnauthorized を返す。
func (svc *AuthService) Authenticate(_ context.Context, token string) (model.Principal, error) {
	if token != "" && svc.paasKey.Matches(token) {
		return model.Principal{Kind: model.PrincipalPaaS}, nil
	}
	return model.Principal{}, model.ErrUnauthorized
}
