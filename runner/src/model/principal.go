// Package model は runner だけが使うモデルを持つ。複数のサービスで使うものは shared/model に置く。
package model

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
)

// minPaaSKeyLength は PaaS の鍵の最小の長さ。
// 推測や総当たりで当てられないよう、ランダムな 32 文字以上を求める。
const minPaaSKeyLength = 32

// ErrUnauthorized は、鍵が無いか正しくないことを表す(API では 401)。
var ErrUnauthorized = errors.New("鍵が無いか、正しくありません")

// PrincipalKind は API を呼んだのが誰か(どの鍵か)の種類。
type PrincipalKind string

const (
	// PrincipalPaaS は PaaS の鍵。すべての操作ができる。
	PrincipalPaaS PrincipalKind = "paas"
	// Workload の鍵(PrincipalWorkload)は段階 8 で足す。
)

// Principal は認証を通った呼び出し元。
type Principal struct {
	Kind PrincipalKind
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
// 比べるときに時間の差から中身を推測されないよう、値はハッシュにして持ち、一定時間で比べる。
type PaaSKey struct {
	digest [sha256.Size]byte
}

// NewPaaSKey は PaaS の鍵を作る。短すぎる鍵は、当てられやすいので断る。
func NewPaaSKey(value string) (PaaSKey, error) {
	if len(value) < minPaaSKeyLength {
		// 鍵そのものはエラーに入れない(ログに出さないため)
		return PaaSKey{}, fmt.Errorf("PAAS_API_KEY は %d 文字以上にしてください(今は %d 文字)", minPaaSKeyLength, len(value))
	}
	return PaaSKey{digest: sha256.Sum256([]byte(value))}, nil
}

// Matches は送られた鍵が PaaS の鍵と同じかを返す。
// 長さが違っても比べる時間が変わらないよう、ハッシュどうしを一定時間で比べる。
// 空の鍵は、鍵が送られていないということなので、常に一致しない。
func (key PaaSKey) Matches(token string) bool {
	if token == "" {
		return false
	}
	tokenDigest := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(key.digest[:], tokenDigest[:]) == 1
}
