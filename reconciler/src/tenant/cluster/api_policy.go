package cluster

import (
	"net/netip"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/launchs-org/reconciler/base/rule"
	"github.com/launchs-org/reconciler/tenant/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

const (
	// apiPodLabel と apiPodName は、クラスタの中で動く runner の Pod のラベル(deploy/base の runner と同じにする)
	apiPodLabel = "app.kubernetes.io/name"
	apiPodName  = "runner"
	// apiPolicyName は、API への通信を許す NetworkPolicy の名前。namespace ごとに1つ。
	apiPolicyName = "launchs-api"
)

// apiPolicyManifest は、ラベルの付いた Pod にだけ、実行基盤の API への通信を許す NetworkPolicy を組み立てる。
// NetworkPolicy は足し算なので、Tenant の決まり(クラスタの中のアドレスを塞ぐ)に、この宛先だけが加わる。
func apiPolicyManifest(tenant model.Tenant, access rule.APIAccess) *networkingv1.NetworkPolicy {
	tcp, port := corev1.ProtocolTCP, intstr.FromInt32(int32(access.Port()))
	return &networkingv1.NetworkPolicy{
		TypeMeta:   metav1.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: "NetworkPolicy"},
		ObjectMeta: metav1.ObjectMeta{Name: apiPolicyName, Namespace: tenant.Namespace(), Labels: tenantLabels(tenant)},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{MatchLabels: map[string]string{sharedmodel.LabelAPIAccess: sharedmodel.APIAccessValue}},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeEgress},
			Egress: []networkingv1.NetworkPolicyEgressRule{{
				To: apiPeers(access), Ports: []networkingv1.NetworkPolicyPort{{Protocol: &tcp, Port: &port}},
			}},
		},
	}
}

// apiPeers は、API の宛先を返す。クラスタの中なら、その namespace の runner の Pod だけにする(同じ namespace の logger などには届かせない)。
func apiPeers(access rule.APIAccess) []networkingv1.NetworkPolicyPeer {
	if access.Namespace() == "" {
		return cidrPeers(access.CIDRs())
	}
	return []networkingv1.NetworkPolicyPeer{{
		NamespaceSelector: namespaceByName(access.Namespace()),
		PodSelector:       &metav1.LabelSelector{MatchLabels: map[string]string{apiPodLabel: apiPodName}},
	}}
}

// cidrPeers は、アドレスの範囲を、NetworkPolicy の宛先にする。
func cidrPeers(prefixes []netip.Prefix) []networkingv1.NetworkPolicyPeer {
	peers := make([]networkingv1.NetworkPolicyPeer, 0, len(prefixes))
	for _, prefix := range prefixes {
		peers = append(peers, networkingv1.NetworkPolicyPeer{IPBlock: &networkingv1.IPBlock{CIDR: prefix.String()}})
	}
	return peers
}
