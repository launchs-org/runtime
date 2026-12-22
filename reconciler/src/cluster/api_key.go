package cluster

import (
	"net/netip"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

const (
	// apiAuthorizationEnv は、実行基盤の API の鍵を渡す環境変数の名前。
	apiAuthorizationEnv = "LAUNCHS_API_TOKEN"
	// apiURLEnv は、実行基盤の API の URL を渡す環境変数の名前。
	apiURLEnv = "LAUNCHS_API_URL"
	// apiPodLabel と apiPodName は、クラスタの中で動く runner の Pod のラベル(deploy/base の runner と同じにする)
	apiPodLabel = "app.kubernetes.io/name"
	apiPodName  = "runner"
	// apiKeyField は、鍵の Secret の中のキー。
	apiKeyField = "token"
	// apiPolicyName は、API への通信を許す NetworkPolicy の名前。namespace ごとに1つ。
	apiPolicyName = "launchs-api"
)

// apiKeySecretName は、鍵の Secret の名前。利用者の秘密の値の Secret とは分け、名前に鍵の ID を入れる。
// 巻き戻しで鍵を作り直したときに、版の Secret を変えずに、新しい鍵だけを渡せるようにするため。
func apiKeySecretName(config string, key *model.APIKey) string {
	return config + "-key-" + key.ID
}

// apiKeyManifest は、鍵の Secret を組み立てる。
func apiKeyManifest(workload model.Workload, owner metav1.Object) *corev1.Secret {
	return &corev1.Secret{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: metav1.ObjectMeta{
			Name: apiKeySecretName(configName(workload, owner), workload.Spec.APIKey), Namespace: workload.Namespace(),
			Labels: versionLabels(workload), OwnerReferences: []metav1.OwnerReference{ownerReference(owner)},
		},
		Immutable: ptr.To(true), Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{apiKeyField: []byte(workload.Spec.APIKey.Token.Reveal())},
	}
}

// addAPIAccess は、api_permissions のある版の Pod に、鍵と URL の環境変数と、通信を許すラベルを付ける。
// 環境変数は最後に足す。同じ名前を利用者が指定していても、後のもの(こちら)が使われる。
func addAPIAccess(template *corev1.PodTemplateSpec, workload model.Workload, config string) {
	key := workload.Spec.APIKey
	if key == nil {
		return
	}
	template.Labels[sharedmodel.LabelAPIAccess] = sharedmodel.APIAccessValue
	container := &template.Spec.Containers[0]
	container.Env = append(container.Env,
		corev1.EnvVar{Name: apiAuthorizationEnv, ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: apiKeySecretName(config, key)}, Key: apiKeyField,
		}}},
		corev1.EnvVar{Name: apiURLEnv, Value: key.URL})
}

// apiPolicyManifest は、ラベルの付いた Pod にだけ、実行基盤の API への通信を許す NetworkPolicy を組み立てる。
// NetworkPolicy は足し算なので、Tenant の決まり(クラスタの中のアドレスを塞ぐ)に、この宛先だけが加わる。
func apiPolicyManifest(tenant model.Tenant, access model.APIAccess) *networkingv1.NetworkPolicy {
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
func apiPeers(access model.APIAccess) []networkingv1.NetworkPolicyPeer {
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
