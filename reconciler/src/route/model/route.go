// Package model は、Route の、反映するべき値と決まりを持つ。
package model

import (
	"errors"
	"slices"

	"github.com/launchs-org/reconciler/base/rule"

	sharedmodel "github.com/launchs-org/shared/model"
)

// routeBasePriority は、Route の優先順位の下駄。Traefik が優先順位を付けない規則に、ルールの文字数(数十から数百)を使うので、
// それらと混ざらないよう、十分に大きくする。
const routeBasePriority = 1000

// ErrRoutePortMissing は、向け先の版に、Route が指す http のポートが無いことを表す。
// runner が確かめて断るので、普段は起きない(DB の不整合)。
var ErrRoutePortMissing = errors.New("向け先に、Route が指すポートがありません")

// Route は、反映するべき Route と、その向け先。
type Route struct {
	ID           sharedmodel.RouteID
	TenantID     sharedmodel.TenantID
	Host         string
	Path         string
	Port         string // 向け先のポートの name
	Generation   int64
	WorkloadName string                   // 向け先の Workload の name(Service の名前)
	CurrentPorts []sharedmodel.PortRecord // 向け先の今の版のポート
	// OlderPorts は、今の版への切り替えの途中だけの、前の版のポート(反映し終わった版が先、次に新しい順)。終わっていれば空
	OlderPorts      [][]sharedmodel.PortRecord
	DeleteRequested bool
	TenantReady     bool
	TenantDeleting  bool
}

// Namespace は、Route がある namespace 名を返す。
func (route Route) Namespace() string {
	return route.TenantID.Namespace()
}

// Action は、この Route にこの回に行うことを決める。Volume と同じ決まり。
func (route Route) Action() rule.Action {
	switch {
	case route.TenantDeleting:
		return rule.ActionSkip
	case route.DeleteRequested:
		return rule.ActionDelete
	case !route.TenantReady:
		return rule.ActionSkip
	default:
		return rule.ActionApply
	}
}

// ServicePort は、向ける先の Service のポートの番号を返す。exposed は、今の Service が受けている TCP の番号。
//
// 版の切り替えの途中は、Service に、動いている古い版のポートも残っている。前の版の、同じ name の http のポートが
// Service にあれば、その番号にする。同じ name で番号を変えるデプロイの途中で、まだ動いていない番号に向けないため。
// Service に無い番号は、もう受けていないので使わない。無ければ、今の版の番号にする。
func (route Route) ServicePort(exposed []int) (int, error) {
	for _, ports := range route.OlderPorts {
		if number, ok := route.httpPort(ports); ok && slices.Contains(exposed, number) {
			return number, nil
		}
	}
	if number, ok := route.httpPort(route.CurrentPorts); ok {
		return number, nil
	}
	return 0, ErrRoutePortMissing
}

// httpPort は、Route が指す name の http のポートの番号を返す。無ければ false。
func (route Route) httpPort(ports []sharedmodel.PortRecord) (int, bool) {
	for _, port := range ports {
		if port.Name == route.Port && port.Protocol == string(sharedmodel.ProtocolHTTP) {
			return port.Port, true
		}
	}
	return 0, false
}

// Priority は、複数の Route が当たるときの優先順位(大きい方が勝つ)を返す。path の長い方を勝たせる。
func (route Route) Priority() int {
	return routeBasePriority + len(route.Path)
}
