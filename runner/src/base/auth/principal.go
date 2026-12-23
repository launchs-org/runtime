// Package auth は、API を呼んだのが誰で、何をしてよいか(呼び出し元と権限)の値を持つ。
// 鍵をどう確かめるか(api_key)は知らない。どの機能の controller も使うので、base に置く。
package auth

import (
	"errors"

	"github.com/launchs-org/shared/model"
)

// ErrUnauthorized は、鍵が無いか正しくないことを表す(API では 401)。
var ErrUnauthorized = errors.New("鍵が無いか、正しくありません")

// PrincipalKind は API を呼んだのが誰か(どの鍵か)の種類。
type PrincipalKind string

const (
	// PrincipalPaaS は PaaS の鍵。すべての操作ができる。
	PrincipalPaaS PrincipalKind = "paas"
	// PrincipalWorkload は Workload の鍵。Spec の api_permissions の範囲だけができる。
	PrincipalWorkload PrincipalKind = "workload"
)

// Principal は認証を通った呼び出し元。
type Principal struct {
	Kind        PrincipalKind
	keyID       string // Workload の鍵の ID。ここから下は Workload の鍵だけ
	tenantID    model.TenantID
	permissions []Permission
}

// NewPaaSPrincipal は、PaaS の鍵で認証を通った呼び出し元を作る。
// Kind を外から書き換えて、鍵を確かめずに PaaS を名乗れないようにするため、作り方を1つにする。
func NewPaaSPrincipal() Principal {
	return Principal{Kind: PrincipalPaaS}
}

// IsPaaS は PaaS の鍵で呼ばれたかを返す。
func (principal Principal) IsPaaS() bool {
	return principal.Kind == PrincipalPaaS
}
