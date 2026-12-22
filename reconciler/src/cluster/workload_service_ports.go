package cluster

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// maxServicePorts は、入れ替えの間の Service に並べるポートの上限。
// Kubernetes の Service は、ポートを 100 個までしか持てない。
const maxServicePorts = 100

// portKey は、Service のポートを、通信の種類と番号で見分ける値(同じ Workload の中で重ならない)。
type portKey struct {
	protocol corev1.Protocol
	number   int32
}

// keyOf は、Service のポートの portKey を返す。
func keyOf(port corev1.ServicePort) portKey {
	return portKey{protocol: port.Protocol, number: port.Port}
}

// nameOf は、通信の種類と番号の名前(`t80`、`u53`)を返す。
func (key portKey) nameOf() string {
	return portNameOf(key.protocol, int(key.number))
}

// targetValid は、targetPort が、そのポートの番号の名前か、番号そのものかを返す。
// どちらでもなければ、手で他のコンテナのポートへ向けられたとみなして、直す。
func targetValid(port corev1.ServicePort) bool {
	target := port.TargetPort
	if target.Type == intstr.String {
		return target.StrVal == keyOf(port).nameOf()
	}
	return target.IntVal == port.Port
}

// rolloutPorts は、Service に並べるポートを返す。
//
// 入れ替えが終わった(finished)なら、新しい版のポートだけ。
// 終わるまでは、新しい版のポートに、今の Service のポートを足す。古い Instance が、古い番号で受け続けられるようにするため。
// 同じ通信の種類と番号が今もあれば、targetPort は今のまま(名前でも番号でも。段階 2 の番号の Service もそのまま古い Instance に届く)にし、
// 終わってから新しい版だけの形にそろえる。今の targetPort が、その番号の名前でも番号でもなければ、番号の名前に直す。
// 合計が 100 を超えるときは、新しい版に無い古いポートから落とす。
func rolloutPorts(wanted, existing []corev1.ServicePort, finished bool) []corev1.ServicePort {
	if finished {
		return wanted
	}
	current := make(map[portKey]corev1.ServicePort, len(existing))
	for _, port := range existing {
		current[keyOf(port)] = port
	}
	result := make([]corev1.ServicePort, 0, len(wanted)+len(existing))
	seen := make(map[portKey]bool, len(wanted))
	for _, port := range wanted {
		seen[keyOf(port)] = true
		if have, found := current[keyOf(port)]; found && targetValid(have) {
			port.TargetPort = have.TargetPort
		}
		result = append(result, port)
	}
	for _, have := range existing {
		if seen[keyOf(have)] || len(result) >= maxServicePorts {
			continue
		}
		seen[keyOf(have)] = true
		port := corev1.ServicePort{Name: keyOf(have).nameOf(), Port: have.Port, Protocol: have.Protocol, TargetPort: intstr.FromString(keyOf(have).nameOf())}
		if targetValid(have) {
			port.TargetPort = have.TargetPort
		}
		result = append(result, port)
	}
	return result
}
