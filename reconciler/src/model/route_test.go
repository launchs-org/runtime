package model

import (
	"errors"
	"testing"

	sharedmodel "github.com/launchs-org/shared/model"
)

// TestRoute_ServicePort は、反映し終わった版の番号を先に使い、http でないポートを使わないことを確かめる。
func TestRoute_ServicePort(test *testing.T) {
	web := func(number int, protocol string) []sharedmodel.PortRecord {
		return []sharedmodel.PortRecord{{Name: "other", Port: 1, Protocol: "http"}, {Name: "web", Port: number, Protocol: protocol}}
	}
	cases := []struct {
		name             string
		settled, current []sharedmodel.PortRecord
		want             int // 0 なら ErrRoutePortMissing
	}{
		{name: "番号を変えるデプロイの途中は、反映し終わった版の番号", settled: web(80, "http"), current: web(8080, "http"), want: 80},
		{name: "まだ一度も反映し終わっていなければ、今の版の番号", current: web(8080, "http"), want: 8080},
		{name: "反映し終わった版で http でなければ、今の版の番号", settled: web(80, "tcp"), current: web(8080, "http"), want: 8080},
		{name: "どちらにも無ければ失敗", settled: web(80, "tcp")},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			got, err := Route{Port: "web", SettledPorts: testCase.settled, CurrentPorts: testCase.current}.ServicePort()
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
