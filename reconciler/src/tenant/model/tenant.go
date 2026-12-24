// Package model は、反映するべき Tenant の値を持つ。
package model

import "github.com/launchs-org/shared/model"

// Tenant は、DB に書かれた、反映するべき Tenant の姿(runner が受け付けた内容)。
type Tenant struct {
	ID              model.TenantID
	Quota           model.Quota
	DeleteRequested bool // true なら、namespace を消す
}

// Namespace は Tenant の namespace 名を返す。
func (tenant Tenant) Namespace() string {
	return tenant.ID.Namespace()
}
