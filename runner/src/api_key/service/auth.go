// Package service は、API の鍵を確かめ、できる操作かと、呼びすぎていないかを判断する。
package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/launchs-org/runner/api_key/model"
	"github.com/launchs-org/runner/base/auth"
	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// APIKeyStore は、Workload の鍵と、権限の対象を読む(repository が満たす)。
type APIKeyStore interface {
	// Find は、使える鍵を返す。無ければ auth.ErrUnauthorized。
	Find(ctx context.Context, id string) (model.APIKeyRecord, error)
	// Target は、Workload の Tenant と name を返す。無ければ rule.ErrWorkloadNotFound。
	Target(ctx context.Context, id sharedmodel.WorkloadID) (sharedmodel.TenantID, string, error)
}

// AuthService は API に送られた鍵を確かめて、呼び出し元(Principal)を返し、できる操作かを確かめる。
type AuthService struct {
	paasKey model.PaaSKey
	keys    APIKeyStore
	token   func(id string) secret.Value // 鍵の ID から、正しい鍵を作る(shared/secret の Cipher.APIToken)
}

// NewAuthService は AuthService を作る。
func NewAuthService(paasKey model.PaaSKey, keys APIKeyStore, token func(id string) secret.Value) *AuthService {
	return &AuthService{paasKey: paasKey, keys: keys, token: token}
}

// Authenticate は鍵を確かめる。正しくなければ auth.ErrUnauthorized を返す(DB を読めなければ、その失敗を返す)。
func (svc *AuthService) Authenticate(ctx context.Context, token string) (auth.Principal, error) {
	if svc.paasKey.Matches(token) {
		return auth.NewPaaSPrincipal(), nil
	}
	id, ok := secret.ParseAPIToken(token)
	// 形だけ正しい偽の鍵で、呼び出しのたびに DB へ問い合わせさせられないよう、先に鍵の値を確かめる
	// (回数の制限は、認証を通った後にしか数えないため)
	if !ok || !secret.MatchesAPIToken(token, secret.HashAPIToken(svc.token(id).Reveal())) {
		return auth.Principal{}, auth.ErrUnauthorized
	}
	record, err := svc.keys.Find(ctx, id)
	if err != nil {
		return auth.Principal{}, fmt.Errorf("鍵の確認: %w", err)
	}
	if !secret.MatchesAPIToken(token, record.TokenHash) {
		return auth.Principal{}, auth.ErrUnauthorized
	}
	return auth.NewWorkloadPrincipal(record.ID, record.TenantID, record.Permissions), nil
}

// Authorize は、呼び出し元が Workload に action をしてよいかを確かめる。だめなら auth.ErrForbidden。
// Workload が無いときも同じにする。分けると、他の Tenant の Workload の ID があるかが分かるため。
func (svc *AuthService) Authorize(ctx context.Context, principal auth.Principal, action rule.Action, id sharedmodel.WorkloadID) error {
	if principal.IsPaaS() {
		return nil
	}
	tenantID, name, err := svc.keys.Target(ctx, id)
	if errors.Is(err, rule.ErrWorkloadNotFound) {
		return auth.ErrForbidden
	}
	if err != nil {
		return fmt.Errorf("権限の対象の確認: %w", err)
	}
	if !principal.Allows(action, tenantID, name) {
		return auth.ErrForbidden
	}
	return nil
}
