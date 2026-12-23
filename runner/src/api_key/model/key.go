// Package model は、API の鍵(PaaS の鍵と、Workload の鍵)の値を持つ。
package model

import (
	sharedmodel "github.com/launchs-org/shared/model"
)

// APIKeyRecord は、DB から読んだ、使える Workload の鍵と、その版の権限。
type APIKeyRecord struct {
	ID          string
	TokenHash   []byte
	TenantID    sharedmodel.TenantID
	Permissions []sharedmodel.PermissionRecord
}

// PaaSKey は PaaS の鍵。環境変数で1つ設定する。
// 鍵の決まり(長さ、ハッシュ、一定時間の比較)は logger の鍵と同じなので、shared/model の SharedKey に任せる。
type PaaSKey struct {
	key sharedmodel.SharedKey
}

// NewPaaSKey は PaaS の鍵を作る。短すぎる鍵は、当てられやすいので断る。
func NewPaaSKey(value string) (PaaSKey, error) {
	key, err := sharedmodel.NewSharedKey("PAAS_API_KEY", value)
	if err != nil {
		return PaaSKey{}, err
	}
	return PaaSKey{key: key}, nil
}

// Matches は送られた鍵が PaaS の鍵と同じかを返す。空の鍵は常に一致しない。
func (key PaaSKey) Matches(token string) bool {
	return key.key.Matches(token)
}
