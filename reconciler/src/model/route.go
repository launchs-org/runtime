package model

import (
	"errors"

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
	ID              sharedmodel.RouteID
	TenantID        sharedmodel.TenantID
	Host            string
	Path            string
	Port            string // 向け先のポートの name
	Generation      int64
	WorkloadName    string                   // 向け先の Workload の name(Service の名前)
	CurrentPorts    []sharedmodel.PortRecord // 向け先の今の版のポート
	SettledPorts    []sharedmodel.PortRecord // 向け先の、反映し終わった版のポート。まだ無ければ空
	DeleteRequested bool
	TenantReady     bool
	TenantDeleting  bool
}

// Namespace は、Route がある namespace 名を返す。
func (route Route) Namespace() string {
	return route.TenantID.Namespace()
}

// Action は、この Route にこの回に行うことを決める。Volume と同じ決まり。
func (route Route) Action() WorkloadAction {
	switch {
	case route.TenantDeleting:
		return WorkloadSkip
	case route.DeleteRequested:
		return WorkloadDelete
	case !route.TenantReady:
		return WorkloadSkip
	default:
		return WorkloadApply
	}
}

// ServicePort は、向ける先の Service のポートの番号を返す。
//
// 反映し終わった版に、その name の http のポートがあれば、その番号にする。同じ name で番号を変えるデプロイの途中で、
// まだ動いていない番号に向けないため。無ければ(最初の反映の途中か、新しい版で足したポート)今の版の番号にする。
func (route Route) ServicePort() (int, error) {
	for _, ports := range [][]sharedmodel.PortRecord{route.SettledPorts, route.CurrentPorts} {
		for _, port := range ports {
			if port.Name == route.Port && port.Protocol == string(sharedmodel.ProtocolHTTP) {
				return port.Port, nil
			}
		}
	}
	return 0, ErrRoutePortMissing
}

// Priority は、複数の Route が当たるときの優先順位(大きい方が勝つ)を返す。path の長い方を勝たせる。
func (route Route) Priority() int {
	return routeBasePriority + len(route.Path)
}
