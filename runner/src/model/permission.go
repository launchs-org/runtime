package model

import (
	"errors"
	"fmt"
	"slices"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// ErrForbidden は、鍵は正しいが、その操作の権限が無いことを表す(API では 403)。
var ErrForbidden = errors.New("この操作の権限がありません")

const (
	// anyWorkload は、Tenant の中のすべての Workload を表す。name の決まり(英小文字で始まる)と重ならない。
	anyWorkload = "*"
	// maxPermissions は、1つの Spec の api_permissions の最大の数。
	maxPermissions = 50
)

// PermissionInput は、API で受け取った api_permissions の1項目。
type PermissionInput struct {
	Action   string
	Workload string
}

// Permission は、Workload の鍵でできることの1つ。同じ Tenant の中の、対象の Workload への操作。
type Permission struct {
	action   rule.Action
	workload string // 対象の name か、すべてを表す *
}

// Action は、許す操作を返す。
func (permission Permission) Action() rule.Action { return permission.action }

// Workload は、対象の Workload の name か * を返す。
func (permission Permission) Workload() string { return permission.workload }

// newPermissions は、api_permissions を確かめて作る。
// 対象の Workload があるかは確かめない(後から作ることがあり、無ければ何もできないだけのため)。
func newPermissions(list *problemList, prefix string, inputs []PermissionInput) []Permission {
	if len(inputs) > maxPermissions {
		list.Add(prefix, fmt.Sprintf("%d 個までにしてください", maxPermissions))
		return nil
	}
	permissions := make([]Permission, 0, len(inputs))
	for index, input := range inputs {
		field := fmt.Sprintf("%s[%d]", prefix, index)
		permission := Permission{action: rule.Action(input.Action), workload: input.Workload}
		valid := true
		if !permission.action.Valid() {
			list.Add(field+".action", "workload.read、workload.scale、workload.restart、workload.logs のどれかにしてください")
			valid = false
		}
		if input.Workload != anyWorkload {
			if message := rule.Name(input.Workload); message != "" {
				list.Add(field+".workload", message+"(すべての Workload なら * )")
				valid = false
			}
		}
		if !valid {
			continue
		}
		if slices.Contains(permissions, permission) {
			list.Add(field, "同じ組がほかにあります")
			continue
		}
		permissions = append(permissions, permission)
	}
	return permissions
}

// RestorePermissions は、DB から読んだ権限を戻す。
func RestorePermissions(records []sharedmodel.PermissionRecord) []Permission {
	var permissions []Permission
	for _, record := range records {
		permissions = append(permissions, Permission{action: rule.Action(record.Action), workload: record.Workload})
	}
	return permissions
}

// permissionRecords は、権限を DB の形にする。
func permissionRecords(permissions []Permission) []sharedmodel.PermissionRecord {
	var records []sharedmodel.PermissionRecord
	for _, permission := range permissions {
		records = append(records, sharedmodel.PermissionRecord{Action: string(permission.action), Workload: permission.workload})
	}
	return records
}

// samePermissions は、権限の一覧が、並び順を無視して同じかを返す。同じ組は一覧の中に1つしか無い(作るときに確かめている)。
func samePermissions(left, right []Permission) bool {
	return len(left) == len(right) && !slices.ContainsFunc(left, func(permission Permission) bool { return !slices.Contains(right, permission) })
}

// APIPermissions は、この版の Workload が、実行基盤の API でできることを返す。
func (spec Spec) APIPermissions() []Permission { return spec.permissions }
