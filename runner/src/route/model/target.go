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
	Ports    []sharedmodel.PortRecord // 今の版のポート
}

// Accept は、この Workload の port に Route を向けてよいかを確かめる。
// 向けられるのは、削除中でない long_running の、protocol が http のポートだけ。
func (target RouteTarget) Accept(port string) error {
	switch {
	case target.Type != sharedmodel.WorkloadTypeLongRunning:
		return ErrRouteTargetIsJob
	case target.Deleting:
		return rule.ErrWorkloadDeleting
	case !hasHTTPPort(target.Ports, port):
		return rule.NewInputError("port", "向け先の今の版に、この name の http のポートがありません")
	default:
		return nil
	}
}

// hasHTTPPort は、ports に、その name の http のポートがあるかを返す。
func hasHTTPPort(ports []sharedmodel.PortRecord, name string) bool {
	return slices.ContainsFunc(ports, func(port sharedmodel.PortRecord) bool {
		return port.Name == name && port.Protocol == string(sharedmodel.ProtocolHTTP)
	})
}
