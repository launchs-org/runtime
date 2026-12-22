// Package model は runner だけが使うモデルを持つ。複数のサービスで使うものは shared/model に置く。
package model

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

// PaaSKey は PaaS の鍵。環境変数で1つ設定する。
// 鍵の決まり(長さ、ハッシュ、一定時間の比較)は logger の鍵と同じなので、shared/model の SharedKey に任せる。
type PaaSKey struct {
	key model.SharedKey
}

// NewPaaSKey は PaaS の鍵を作る。短すぎる鍵は、当てられやすいので断る。
func NewPaaSKey(value string) (PaaSKey, error) {
	key, err := model.NewSharedKey("PAAS_API_KEY", value)
	if err != nil {
		return PaaSKey{}, err
	}
	return PaaSKey{key: key}, nil
}

// Matches は送られた鍵が PaaS の鍵と同じかを返す。空の鍵は常に一致しない。
func (key PaaSKey) Matches(token string) bool {
	return key.key.Matches(token)
}
