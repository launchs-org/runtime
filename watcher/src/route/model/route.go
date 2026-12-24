// Package model は、Route の値と、状態の判断を持つ。
package model

import (
	"github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/base/rule"
)

// Route の status の値は、runner と同じ意味で使う。
const (
	// RouteCreating は、今の向け先がまだ反映されていない。
	RouteCreating = "creating"
	// RouteReady は、今の向け先が反映された。
	RouteReady = "ready"
)

// routeForeign は、Ingress が使えないときの reason。
const routeForeign = "同じ名前の別の Ingress があるので使えません"

// Route は、DB の Route のうち、watcher が判断するのに要るもの。
type Route struct {
	ID                 model.RouteID
	TenantID           model.TenantID
	Generation         int64
	DeleteRequested    bool
	TenantDeleting     bool
	Status             *string
	Reason             *string
	ObservedGeneration *int64
}

// Namespace は、Route がある namespace 名を返す。
func (route Route) Namespace() string {
	return route.TenantID.Namespace()
}

// Action は、この Route にこの回に行うことを決める。
func (route Route) Action() rule.Action {
	switch {
	case route.TenantDeleting:
		return rule.ActionSkip
	case route.DeleteRequested:
		return rule.ActionFinishDelete
	default:
		return rule.ActionObserve
	}
}

// IngressObservation は、Kubernetes にある Route の Ingress の様子。
type IngressObservation struct {
	Found       bool // この Route の Ingress がある
	Foreign     bool // 同じ名前の、この Route のものではない Ingress がある
	Terminating bool // 消している途中
	Generation  int64
}

// RouteState は、判断した Route の状態。
type RouteState struct {
	Status             string
	Reason             *string
	ObservedGeneration int64
}

// Judge は、Route の状態を判断する。Ingress が今の generation で作られていれば ready。
// Ingress がまだ一度も無ければ、書くことが無いので false。
func (observation IngressObservation) Judge(route Route) (RouteState, bool) {
	state := RouteState{Status: RouteCreating, ObservedGeneration: route.Generation}
	switch {
	case observation.Foreign:
		reason := routeForeign
		state.Reason = &reason
	case !observation.Found && route.Status == nil:
		return RouteState{}, false
	case observation.Found && !observation.Terminating && observation.Generation == route.Generation:
		state.Status = RouteReady
	}
	return state, true
}

// Matches は、DB にある状態が、判断した状態と同じかを返す。
func (route Route) Matches(state RouteState) bool {
	sameReason := (route.Reason == nil) == (state.Reason == nil) && (route.Reason == nil || *route.Reason == *state.Reason)
	return route.Status != nil && *route.Status == state.Status && sameReason &&
		route.ObservedGeneration != nil && *route.ObservedGeneration == state.ObservedGeneration
}
