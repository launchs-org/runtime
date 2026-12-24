package model

import (
	"errors"
	"testing"

	"github.com/launchs-org/reconciler/base/rule"

	sharedmodel "github.com/launchs-org/shared/model"
)

// TestRoute_ServicePort は、切り替えの途中は、Service に残っている前の版の番号を先に使い、http でないポートを使わないことを確かめる。
func TestRoute_ServicePort(test *testing.T) {
	web := func(number int, protocol string) []sharedmodel.PortRecord {
		return []sharedmodel.PortRecord{{Name: "other", Port: 1, Protocol: "http"}, {Name: "web", Port: number, Protocol: protocol}}
	}
	cases := []struct {
		name    string
		older   [][]sharedmodel.PortRecord
		current []sharedmodel.PortRecord
		exposed []int
		want    int // 0 なら ErrRoutePortMissing
	}{
		{name: "番号を変えるデプロイの途中は、反映し終わった版の番号", older: [][]sharedmodel.PortRecord{web(80, "http")}, current: web(8080, "http"), exposed: []int{80, 8080}, want: 80},
		{name: "まだ一度も反映し終わっていなければ、今の版の番号", current: web(8080, "http"), want: 8080},
		{name: "記録が遅れて、終わった版の番号が Service に無ければ、間の版の番号", older: [][]sharedmodel.PortRecord{web(80, "http"), web(9090, "http")}, current: web(7070, "http"), exposed: []int{7070, 9090}, want: 9090},
		{name: "前の版の番号がどれも Service に無ければ、今の版の番号", older: [][]sharedmodel.PortRecord{web(80, "http")}, current: web(8080, "http"), exposed: []int{8080}, want: 8080},
		{name: "反映し終わった版で http でなければ、今の版の番号", older: [][]sharedmodel.PortRecord{web(80, "tcp")}, current: web(8080, "http"), exposed: []int{80, 8080}, want: 8080},
		{name: "どちらにも無ければ失敗", older: [][]sharedmodel.PortRecord{web(80, "tcp")}, exposed: []int{80}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			got, err := Route{Port: "web", OlderPorts: testCase.older, CurrentPorts: testCase.current}.ServicePort(testCase.exposed)
			if got != testCase.want || errors.Is(err, ErrRoutePortMissing) != (testCase.want == 0) {
				test.Errorf("%d のはずが %d、%v でした", testCase.want, got, err)
			}
		})
	}
}

// TestRoute_Priority は、path の長い方が大きくなることを確かめる。
func TestRoute_Priority(test *testing.T) {
	if short, long := (Route{Path: "/"}).Priority(), (Route{Path: "/api"}).Priority(); short >= long || short <= routeBasePriority {
		test.Errorf("長い path の方が大きいはずが %d、%d でした", short, long)
	}
}

// TestRoute_Action は、Tenant の削除中は何もせず、削除は Tenant が ready でなくても行い、反映は ready になってから行うことを確かめる。
func TestRoute_Action(test *testing.T) {
	cases := []struct {
		name string
		row  Route
		want rule.Action
	}{
		{"Tenant が ready", Route{TenantReady: true}, rule.ActionApply},
		{"Tenant がまだ ready でない", Route{}, rule.ActionSkip},
		{"ready でなくても削除はする", Route{DeleteRequested: true}, rule.ActionDelete},
		{"Tenant ごと消える", Route{TenantReady: true, TenantDeleting: true, DeleteRequested: true}, rule.ActionSkip},
	}
	for _, testCase := range cases {
		if got := testCase.row.Action(); got != testCase.want {
			test.Errorf("%s: %v のはずが %v でした", testCase.name, testCase.want, got)
		}
	}
	if got := (Route{TenantID: "abc"}).Namespace(); got != "t-abc" {
		test.Errorf("t-abc のはずが %s でした", got)
	}
}
