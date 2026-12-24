package model

import (
	"testing"

	"github.com/launchs-org/watcher/base/rule"
)

// TestIngressObservation_Judge は、今の世代の Ingress があるときだけ ready にすることを確かめる。
func TestIngressObservation_Judge(test *testing.T) {
	ready := RouteReady
	cases := []struct {
		name        string
		status      *string
		observation IngressObservation
		want        string // 空なら書かない
		reason      string
	}{
		{name: "まだ一度も無ければ書かない"},
		{name: "今の世代なら ready", observation: IngressObservation{Found: true, Generation: 3}, want: RouteReady},
		{name: "付け替える前の世代なら creating", status: &ready, observation: IngressObservation{Found: true, Generation: 2}, want: RouteCreating},
		{name: "消している途中は creating", observation: IngressObservation{Found: true, Terminating: true, Generation: 3}, want: RouteCreating},
		{name: "前はあったのに無くなれば creating", status: &ready, want: RouteCreating},
		{name: "別の Ingress", observation: IngressObservation{Foreign: true}, want: RouteCreating, reason: routeForeign},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			route := Route{Generation: 3, Status: testCase.status}
			state, known := testCase.observation.Judge(route)
			reason := ""
			if state.Reason != nil {
				reason = *state.Reason
			}
			if known != (testCase.want != "") || state.Status != testCase.want || reason != testCase.reason || (known && state.ObservedGeneration != 3) {
				test.Fatalf("%q、%q のはずが %+v、%v でした", testCase.want, testCase.reason, state, known)
			}
			if !known {
				return
			}
			if route.Matches(state) {
				test.Error("世代をまだ書いていないので、違うはずです")
			}
			route.Status, route.Reason, route.ObservedGeneration = &state.Status, state.Reason, &state.ObservedGeneration
			if !route.Matches(state) {
				test.Error("書いた後は、同じはずです")
			}
		})
	}
}

// TestRoute_Action は、Tenant の削除中は何もせず、削除を受け付けたものは消え終わりを見ることを確かめる。
func TestRoute_Action(test *testing.T) {
	cases := []struct {
		name  string
		route Route
		want  rule.Action
	}{
		{"普通", Route{}, rule.ActionObserve},
		{"削除を受け付けた", Route{DeleteRequested: true}, rule.ActionFinishDelete},
		{"Tenant が削除中", Route{TenantDeleting: true, DeleteRequested: true}, rule.ActionSkip},
	}
	for _, testCase := range cases {
		if got := testCase.route.Action(); got != testCase.want {
			test.Errorf("%s: %v のはずが %v でした", testCase.name, testCase.want, got)
		}
	}
}
