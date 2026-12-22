package service

import sharedmodel "github.com/launchs-org/shared/model"

// AuthService は、受け取りに送られた鍵(LOGGER_INGEST_KEY)を確かめる。
type AuthService struct {
	key sharedmodel.SharedKey
}

// NewAuthService は AuthService を作る。
func NewAuthService(key sharedmodel.SharedKey) *AuthService {
	return &AuthService{key: key}
}

// Authenticate は、送られた鍵が正しいかを返す。
func (svc *AuthService) Authenticate(token string) bool {
	return svc.key.Matches(token)
}
