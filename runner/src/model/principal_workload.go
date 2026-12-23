package model

import (
	"slices"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// APIKeyRecord は、DB から読んだ、使える Workload の鍵と、その版の権限。
type APIKeyRecord struct {
	ID          string
	TokenHash   []byte
	TenantID    sharedmodel.TenantID
	Permissions []sharedmodel.PermissionRecord
}

// NewWorkloadPrincipal は、Workload の鍵で認証を通った呼び出し元を作る。ハッシュは、呼ぶ前に確かめておく。
func NewWorkloadPrincipal(record APIKeyRecord) Principal {
	return Principal{Kind: PrincipalWorkload, keyID: record.ID, tenantID: record.TenantID, permissions: RestorePermissions(record.Permissions)}
}

// KeyID は、Workload の鍵の ID を返す。PaaS の鍵なら空。
func (principal Principal) KeyID() string { return principal.keyID }

// Allows は、tenantID の中の name の Workload に、action ができるかを返す。
// Workload の鍵は、自分の Tenant の中の、権限に書いた対象だけ。
func (principal Principal) Allows(action rule.Action, tenantID sharedmodel.TenantID, name string) bool {
	if principal.IsPaaS() {
		return true
	}
	return principal.Kind == PrincipalWorkload && principal.tenantID == tenantID &&
		slices.ContainsFunc(principal.permissions, func(permission Permission) bool {
			return permission.action == action && (permission.workload == anyWorkload || permission.workload == name)
		})
}

// ReadableNames は、tenantID の Workload の一覧で返してよい name を返す。nil なら絞らない。
// 1つも読めない(別の Tenant か、workload.read が無い)なら ErrForbidden。
func (principal Principal) ReadableNames(tenantID sharedmodel.TenantID) ([]string, error) {
	if principal.Allows(rule.ActionRead, tenantID, anyWorkload) {
		return nil, nil
	}
	if principal.Kind != PrincipalWorkload || principal.tenantID != tenantID {
		return nil, ErrForbidden
	}
	var names []string
	for _, permission := range principal.permissions {
		if permission.action == rule.ActionRead {
			names = append(names, permission.workload)
		}
	}
	if len(names) == 0 {
		return nil, ErrForbidden
	}
	return names, nil
}
