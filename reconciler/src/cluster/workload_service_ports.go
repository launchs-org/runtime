package cluster

import (
	"slices"
	"strconv"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	sharedmodel "github.com/launchs-org/shared/model"
)

// maxServingPort は、ポートの番号の上限。
const maxServingPort = 65535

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

// servicePort は、portKey から、名前と targetPort が名前の Service のポートを作る。
func (key portKey) servicePort() corev1.ServicePort {
	return corev1.ServicePort{Name: key.nameOf(), Port: key.number, Protocol: key.protocol, TargetPort: intstr.FromString(key.nameOf())}
}

// servingPlan は、この回に Service と Deployment の注釈へ入れる、古い版のポートの決め方。
// Service の更新と、Deployment の置き換えは、必ず同じ plan から作る(食い違うと、置き換えた後で Service が古いポートを忘れるため)。
type servingPlan struct {
	kept     []portKey // 新しい版のポートに足す、古い版のポート(入れ替えが終わっていれば空)
	finished bool      // 今の版の入れ替えが終わった(Service を新しい版のポートだけにしてよい)
	carried  []portKey // Deployment の注釈に書くポート(置き換えるときだけ使う)
}

// planServing は、Deployment が今の中身(ハッシュ)のままか、置き換わるのかに合わせて、古いポートの扱いを決める。
//
// ハッシュが同じ: 今の版の入れ替えが終わったかを見る。終われば新しい版のポートだけ。終わっていなければ、注釈のポートを足す。
// ハッシュが違う(これから置き換える): 今の版の入れ替えが終わっていれば、今の版のポート(ひな形のコンテナのポート)を、
// 終わっていなければ、前の注釈をそのまま、古いポートとして足し、注釈にも書く。終わっていない版は、動いている保証が無いので、
// 注釈に入れない(最後に終わった版のポートを残すため)。
func planServing(existing *appsv1.Deployment, hash string) servingPlan {
	annotated := parseServing(existing.Annotations[sharedmodel.AnnotationServingPorts])
	own := existing.Annotations[sharedmodel.AnnotationManifestHash]
	if own == hash {
		finished := rolloutFinished(existing, hash)
		if finished {
			return servingPlan{finished: true, carried: annotated}
		}
		return servingPlan{kept: annotated, carried: annotated}
	}
	if own != "" && rolloutFinished(existing, own) {
		current := templatePorts(existing)
		return servingPlan{kept: current, carried: current}
	}
	return servingPlan{kept: annotated, carried: annotated}
}

// parseServing は、注釈の値(`t80,u53`)を読む。読めない値は、全体を無視する(新しい版のポートだけにする)。
// 手で書き換えられたり壊れたりした値で、Service に変なポートを並べないため。
func parseServing(value string) []portKey {
	if value == "" {
		return nil
	}
	keys := make([]portKey, 0, strings.Count(value, ",")+1)
	for _, token := range strings.Split(value, ",") {
		key, ok := parseServingToken(token)
		if !ok {
			return nil
		}
		keys = append(keys, key)
	}
	return keys
}

// parseServingToken は、`t80` や `u53` の1つを読む。
func parseServingToken(token string) (portKey, bool) {
	if len(token) < 2 {
		return portKey{}, false
	}
	var protocol corev1.Protocol
	switch token[0] {
	case 't':
		protocol = corev1.ProtocolTCP
	case 'u':
		protocol = corev1.ProtocolUDP
	default:
		return portKey{}, false
	}
	number, err := strconv.ParseInt(token[1:], 10, 32)
	if err != nil || number < 1 || number > maxServingPort || strconv.FormatInt(number, 10) != token[1:] {
		return portKey{}, false
	}
	return portKey{protocol: protocol, number: int32(number)}, true
}

// formatServing は、ポートを、決まった並び(通信の種類、番号の順)の注釈の値にする。同じ中身が、同じ文字列になるようにするため。
func formatServing(keys []portKey) string {
	sorted := slices.Clone(keys)
	slices.SortFunc(sorted, func(left, right portKey) int {
		if left.protocol != right.protocol {
			return strings.Compare(string(left.protocol), string(right.protocol))
		}
		return int(left.number) - int(right.number)
	})
	names := make([]string, 0, len(sorted))
	for _, key := range slices.Compact(sorted) {
		names = append(names, key.nameOf())
	}
	return strings.Join(names, ",")
}

// templatePorts は、今の Deployment のひな形のコンテナが開けているポートを返す(TCP と UDP だけ)。
// 今の版のポートを、Service ではなく、Pod のひな形から読むのは、Service が手で変えられても正しい値を得るため。
func templatePorts(existing *appsv1.Deployment) []portKey {
	var keys []portKey
	for _, container := range existing.Spec.Template.Spec.Containers {
		for _, port := range container.Ports {
			protocol := port.Protocol
			if protocol == "" {
				protocol = corev1.ProtocolTCP
			}
			if (protocol == corev1.ProtocolTCP || protocol == corev1.ProtocolUDP) && port.ContainerPort > 0 {
				keys = append(keys, portKey{protocol: protocol, number: port.ContainerPort})
			}
		}
	}
	return keys
}

// rolloutPorts は、Service に並べるポートを返す。新しい版のポートに、古い版のポート(kept)のうち、新しい版に無いものを足す。
// 古い Instance が、古い番号で受け続けられるようにするため。どれも名前と targetPort は番号の名前で、今の Service の値は引き継がない。
func rolloutPorts(wanted []corev1.ServicePort, kept []portKey) []corev1.ServicePort {
	result := slices.Clone(wanted)
	seen := make(map[portKey]bool, len(wanted))
	for _, port := range wanted {
		seen[keyOf(port)] = true
	}
	for _, key := range kept {
		if !seen[key] {
			seen[key] = true
			result = append(result, key.servicePort())
		}
	}
	return result
}
