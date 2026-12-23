package model

import (
	"errors"
	"slices"
)

var (
	// ErrRouteTargetsWorkload は、Route が向いている Workload を消そうとしたことを表す(API では 409 route_targets_workload)。
	ErrRouteTargetsWorkload = errors.New("Route が向いている Workload は削除できません")
	// ErrPortUsedByRoute は、Route が使っているポートを無くそうとしたことを表す(API では 409 port_used_by_route)。
	ErrPortUsedByRoute = errors.New("Route が使っているポートは無くせません")
)

// CheckRoutedPorts は、これから動かす版の ports に、Route が使っているポート(routed)がすべてあるかを確かめる。
// 無くなるか http でなくなれば ErrPortUsedByRoute(Route を向けられるのは http のポートだけ。route/model の RouteTarget)。
func CheckRoutedPorts(routed []string, ports []PortRecord) error {
	for _, name := range routed {
		kept := slices.ContainsFunc(ports, func(port PortRecord) bool {
			return port.Name == name && port.Protocol == string(ProtocolHTTP)
		})
		if !kept {
			return ErrPortUsedByRoute
		}
	}
	return nil
}
