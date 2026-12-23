package rule

import (
	"errors"

	"github.com/google/uuid"

	sharedmodel "github.com/launchs-org/shared/model"
)

// どの機能のものも、どれか1つの Tenant に属するので、Tenant が無い、削除中、は、どの機能でも起きる。
var (
	// ErrTenantNotFound は、Tenant が無い(消え終わった)ことを表す(API では 404)。
	ErrTenantNotFound = errors.New("Tenant が見つかりません")
	// ErrTenantDeleting は、削除中の Tenant を変えようとしたことを表す(API では 409 deleting)。
	ErrTenantDeleting = errors.New("Tenant は削除中です")
)

// ParseTenantID は、文字列を Tenant の ID として読む。UUID でなければ ErrTenantNotFound を返す。
// 形の違う ID は、あり得ない ID なので、「その Tenant は無い」として扱う。
func ParseTenantID(raw string) (sharedmodel.TenantID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return "", ErrTenantNotFound
	}
	return sharedmodel.TenantID(id.String()), nil
}
