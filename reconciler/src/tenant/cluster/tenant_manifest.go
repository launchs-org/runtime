package cluster

import (
	"net/netip"

	"github.com/launchs-org/reconciler/base/rule"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/launchs-org/reconciler/tenant/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// namespaceNameLabel は、Kubernetes が namespace に自動で付けるラベル。名前で namespace を選ぶのに使う。
const namespaceNameLabel = "kubernetes.io/metadata.name"

// dnsNamespace は、クラスタの DNS がある namespace。
const dnsNamespace = "kube-system"

// dnsPort は、DNS の問い合わせのポート。
const dnsPort = 53

// tenantLabels は、Tenant のものに付けるラベル(dev-docs/database.md のラベルの表)。
func tenantLabels(tenant model.Tenant) map[string]string {
	return map[string]string{
		sharedmodel.LabelManagedBy: sharedmodel.ManagedByValue,
		sharedmodel.LabelTenantID:  tenant.ID.String(),
	}
}

// namespaceManifest は Tenant の namespace を組み立てる。
// Pod Security の baseline を強制し、manifest に誤りがあっても、特権コンテナや hostPath を Kubernetes が拒否する。
func namespaceManifest(tenant model.Tenant) *corev1.Namespace {
	labels := tenantLabels(tenant)
	labels[sharedmodel.LabelPodSecurityEnforce] = sharedmodel.PodSecurityBaseline
	return &corev1.Namespace{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Namespace"},
		ObjectMeta: metav1.ObjectMeta{Name: tenant.Namespace(), Labels: labels},
	}
}

// resourceQuotaManifest は Tenant の上限(ResourceQuota)を組み立てる。
// CPU は上限(limits)を付けない決まりなので、確保量(requests)だけを数える。
// limits.cpu を数えると、CPU の上限が無い Pod が作れなくなる(dev-docs/concepts.md)。
// pods は、メモリの確保量が小さい Pod を大量に作って、ノードの Pod の数(既定 110)を使い切られないための上限。
// 利用者(PaaS)が指定する quota には入れず、実行基盤の環境変数(MAX_PODS_PER_TENANT)で決める。
func resourceQuotaManifest(tenant model.Tenant, maxPods int) *corev1.ResourceQuota {
	quota := tenant.Quota
	return &corev1.ResourceQuota{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "ResourceQuota"},
		ObjectMeta: metav1.ObjectMeta{Name: sharedmodel.TenantObjectName, Namespace: tenant.Namespace(), Labels: tenantLabels(tenant)},
		Spec: corev1.ResourceQuotaSpec{Hard: corev1.ResourceList{
			corev1.ResourceRequestsCPU:              *resource.NewMilliQuantity(int64(quota.CPUMillis), resource.DecimalSI),
			corev1.ResourceRequestsMemory:           *resource.NewQuantity(int64(quota.MemoryMiB)<<20, resource.BinarySI),
			corev1.ResourceRequestsEphemeralStorage: *resource.NewQuantity(int64(quota.EphemeralStorageMiB)<<20, resource.BinarySI),
			corev1.ResourceRequestsStorage:          *resource.NewQuantity(int64(quota.VolumeGiB)<<30, resource.BinarySI),
			corev1.ResourcePods:                     *resource.NewQuantity(int64(maxPods), resource.DecimalSI),
		}},
	}
}

// networkPolicyManifest は Tenant の通信の制限を組み立てる(dev-docs/concepts.md の「Tenant」)。
//
//   - 受ける通信: 同じ namespace と、Ingress コントローラーの namespace だけ
//   - 出ていく通信: クラスタの DNS、同じ namespace、インターネット(クラスタ内のアドレスの範囲とメタデータを除く)だけ
//
// クラスタ内の範囲を塞ぐのは、塞がないと kube-system や他の Tenant、API サーバーに届いてしまうため。
func networkPolicyManifest(tenant model.Tenant, rules rule.NetworkRules) *networkingv1.NetworkPolicy {
	sameNamespace := networkingv1.NetworkPolicyPeer{PodSelector: &metav1.LabelSelector{}}
	policy := &networkingv1.NetworkPolicy{
		TypeMeta:   metav1.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: "NetworkPolicy"},
		ObjectMeta: metav1.ObjectMeta{Name: sharedmodel.TenantObjectName, Namespace: tenant.Namespace(), Labels: tenantLabels(tenant)},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress, networkingv1.PolicyTypeEgress},
			Ingress: []networkingv1.NetworkPolicyIngressRule{{From: []networkingv1.NetworkPolicyPeer{
				sameNamespace,
				{NamespaceSelector: namespaceByName(rules.IngressNamespace())},
			}}},
			Egress: []networkingv1.NetworkPolicyEgressRule{
				{To: []networkingv1.NetworkPolicyPeer{{NamespaceSelector: namespaceByName(dnsNamespace)}}, Ports: dnsPorts()},
				{To: []networkingv1.NetworkPolicyPeer{sameNamespace}},
				{To: internetPeers(rules.BlockedCIDRs())},
			},
		},
	}
	// 運用者が足した宛先。指定が無ければ、今までと同じ manifest になる
	for _, destination := range rules.Allowed() {
		port := intstr.FromInt32(int32(destination.Port()))
		tcp := corev1.ProtocolTCP
		policy.Spec.Egress = append(policy.Spec.Egress, networkingv1.NetworkPolicyEgressRule{
			To:    []networkingv1.NetworkPolicyPeer{{NamespaceSelector: namespaceByName(destination.Namespace())}},
			Ports: []networkingv1.NetworkPolicyPort{{Protocol: &tcp, Port: &port}},
		})
	}
	return policy
}

// namespaceByName は、名前で namespace を選ぶ条件を返す。
func namespaceByName(name string) *metav1.LabelSelector {
	return &metav1.LabelSelector{MatchLabels: map[string]string{namespaceNameLabel: name}}
}

// dnsPorts は、DNS の問い合わせに使う UDP と TCP のポート。
func dnsPorts() []networkingv1.NetworkPolicyPort {
	port := intstr.FromInt32(dnsPort)
	udp, tcp := corev1.ProtocolUDP, corev1.ProtocolTCP
	return []networkingv1.NetworkPolicyPort{{Protocol: &udp, Port: &port}, {Protocol: &tcp, Port: &port}}
}

// internetPeers は、インターネットへの通信の許可を返す。全体(0.0.0.0/0 と ::/0)から、塞ぐ範囲を除く。
// NetworkPolicy の except は、同じ種類(IPv4 か IPv6)の範囲しか指せないので、種類ごとに分ける。
func internetPeers(blocked []netip.Prefix) []networkingv1.NetworkPolicyPeer {
	var exceptV4, exceptV6 []string
	for _, prefix := range blocked {
		if prefix.Addr().Is4() {
			exceptV4 = append(exceptV4, prefix.String())
		} else {
			exceptV6 = append(exceptV6, prefix.String())
		}
	}
	return []networkingv1.NetworkPolicyPeer{
		{IPBlock: &networkingv1.IPBlock{CIDR: "0.0.0.0/0", Except: exceptV4}},
		{IPBlock: &networkingv1.IPBlock{CIDR: "::/0", Except: exceptV6}},
	}
}
