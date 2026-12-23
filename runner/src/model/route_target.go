package model

import (
	"slices"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// RouteTarget は、Route の向け先にする Workload の、今の様子。
type RouteTarget struct {
	Type     sharedmodel.WorkloadType
	Deleting bool
	Ports    []PortRecord // 今の版のポート
}

// Accept は、この Workload の port に Route を向けてよいかを確かめる。
// 向けられるのは、削除中でない long_running の、protocol が http のポートだけ。
func (target RouteTarget) Accept(port string) error {
	switch {
	case target.Type != sharedmodel.WorkloadTypeLongRunning:
		return ErrRouteTargetIsJob
	case target.Deleting:
		return ErrWorkloadDeleting
	case !hasHTTPPort(target.Ports, port):
		return rule.NewInputError("port", "向け先の今の版に、この name の http のポートがありません")
	default:
		return nil
	}
}

// hasHTTPPort は、ports に、その name の http のポートがあるかを返す。
func hasHTTPPort(ports []PortRecord, name string) bool {
	return slices.ContainsFunc(ports, func(port PortRecord) bool {
		return port.Name == name && port.Protocol == string(ProtocolHTTP)
	})
}

// CheckRoutedPorts は、これから動かす版の ports に、Route が使っているポート(routed)がすべてあるかを確かめる。
// 無くなるか http でなくなれば ErrPortUsedByRoute。
func CheckRoutedPorts(routed []string, ports []PortRecord) error {
	for _, name := range routed {
		if !hasHTTPPort(ports, name) {
			return ErrPortUsedByRoute
		}
	}
	return nil
}
