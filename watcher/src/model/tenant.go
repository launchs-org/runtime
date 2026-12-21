// Package model は watcher が使うモデルを持つ(Kubernetes の様子から、Tenant の状態を判断する決まり)。
package model

import "github.com/launchs-org/shared/model"

// Tenant の状態の値(DB の status 列。dev-docs/database.md)。
const (
	// StatusCreating は、まだ使える状態になっていない。
	StatusCreating = "creating"
	// StatusReady は、使える状態。
	StatusReady = "ready"
)

// Tenant は、DB に書かれた Tenant のうち、watcher が状態を判断するのに要るもの。
type Tenant struct {
	ID              model.TenantID
	DeleteRequested bool    // true なら、削除を受け付けている
	Status          *string // 今 DB にある状態。NULL はまだ一度も見ていない
	Reason          *string // 今 DB にある理由
}

// Namespace は Tenant の namespace 名を返す。
func (tenant Tenant) Namespace() string {
	return tenant.ID.Namespace()
}

// TenantState は、Kubernetes を見て判断した Tenant の状態。
type TenantState struct {
	Status string
	Reason *string // 使える状態なら nil
}

// Matches は、DB にある状態が、判断した状態と同じかを返す。
// 同じなら書かない(同じ値を書き続けて、DB に無駄な負荷をかけないため)。
func (tenant Tenant) Matches(state TenantState) bool {
	if tenant.Status == nil || *tenant.Status != state.Status {
		return false
	}
	if (tenant.Reason == nil) != (state.Reason == nil) {
		return false
	}
	return tenant.Reason == nil || *tenant.Reason == *state.Reason
}

// TenantObservation は、Kubernetes にある Tenant のものの様子。
type TenantObservation struct {
	NamespaceExists      bool // namespace がある
	NamespaceTerminating bool // namespace を消している途中
	QuotaExists          bool // ResourceQuota がある
	PolicyExists         bool // NetworkPolicy がある
}

// Judge は、様子から状態を判断する。
// namespace が使える状態で、ResourceQuota と NetworkPolicy がそろっていて、はじめて ready にする。
// 上限と通信の制限が無いまま Workload を作れると、他の Tenant に届いてしまうため。
func (observation TenantObservation) Judge() TenantState {
	switch {
	case !observation.NamespaceExists:
		return creating("namespace がまだありません")
	case observation.NamespaceTerminating:
		return creating("namespace を消している途中です")
	case !observation.QuotaExists:
		return creating("ResourceQuota がまだありません")
	case !observation.PolicyExists:
		return creating("NetworkPolicy がまだありません")
	default:
		return TenantState{Status: StatusReady}
	}
}

// creating は、理由つきの creating の状態を作る。
func creating(reason string) TenantState {
	return TenantState{Status: StatusCreating, Reason: &reason}
}
