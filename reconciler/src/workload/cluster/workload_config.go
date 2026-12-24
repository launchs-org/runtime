package cluster

import (
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// configName は、版ごとの ConfigMap と Secret の名前(<name>-v<version>-<持ち主の UID の先頭 8 文字>-<Spec の行のハッシュ 8 文字>)。
// UID を入れるのは、Deployment を作り直したときに、古い Deployment の ConfigMap と Secret(まだ消えていない)と
// 名前がぶつかって、中身の違うものを「作ってある」と誤って使わないため。Spec の行のハッシュ(暗号文のまま、作った時刻を含む)を入れるのは、
// DB を戻すなどで同じ版の番号に違う中身が入ったときに、同じ理由で取り違えないため。読む権限を持たなくても、
// 名前だけで中身が決まる(dev-docs/rbac.md)。
func configName(workload model.Workload, owner metav1.Object) string {
	// Job の Pod のひな形は、作った後で変えられないので、名前に UID を入れられない(作る前に名前を決める必要がある)。
	// job の Spec は版が1つで、指紋に作った時刻が入るので、同じ名前の job を作り直しても、前のものと重ならない
	if _, job := owner.(*batchv1.Job); job {
		return jobConfigName(workload)
	}
	uid := string(owner.GetUID())
	return fmt.Sprintf("%s-v%d-%s-%s", workload.Name, workload.Spec.Version, uid[:min(len(uid), 8)], workload.Spec.Fingerprint)
}

// versionLabels は、版ごとの ConfigMap と Secret に付けるラベル。
func versionLabels(workload model.Workload) map[string]string {
	labels := workloadLabels(workload.Ref())
	labels[sharedmodel.LabelSpecVersion] = fmt.Sprint(workload.Spec.Version)
	return labels
}

// ownerReference は、Deployment を持ち主にする印を返す。
// 持ち主を消せば、ConfigMap、Secret、Service は Kubernetes が消す。
// blockOwnerDeletion を付けると、Foreground で消すときに、これらが消え終わるまで Deployment が残るので、
// watcher は Deployment が無くなったことだけを見れば、消え終わったと分かる(dev-docs/rbac.md)。
func ownerReference(owner metav1.Object) metav1.OwnerReference {
	apiVersion, kind := "apps/v1", "Deployment"
	if _, job := owner.(*batchv1.Job); job {
		apiVersion, kind = "batch/v1", "Job"
	}
	return metav1.OwnerReference{
		APIVersion: apiVersion, Kind: kind, Name: owner.GetName(), UID: owner.GetUID(),
		Controller: ptr.To(true), BlockOwnerDeletion: ptr.To(true),
	}
}

// configMapManifest は、今の版の、秘密でない env と files の ConfigMap を組み立てる。
// 中身が無ければ nil(作らない)。immutable にするのは、上書きすると、ローリング更新中の古い Pod に新しい設定が届くため。
func configMapManifest(workload model.Workload, owner metav1.Object) *corev1.ConfigMap {
	data := map[string]string{}
	for index, item := range workload.Spec.Env {
		if !item.Secret {
			data[envKey(index)] = item.Value.Reveal()
		}
	}
	for index, item := range workload.Spec.Files {
		if !item.Secret {
			data[fileKey(index)] = item.Content.Reveal()
		}
	}
	if len(data) == 0 {
		return nil
	}
	return &corev1.ConfigMap{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
		ObjectMeta: metav1.ObjectMeta{
			Name: configName(workload, owner), Namespace: workload.Namespace(), Labels: versionLabels(workload),
			OwnerReferences: []metav1.OwnerReference{ownerReference(owner)},
		},
		Immutable: ptr.To(true), Data: data,
	}
}

// secretManifest は、今の版の、秘密の env と files の Secret を組み立てる。中身が無ければ nil。
func secretManifest(workload model.Workload, owner metav1.Object) *corev1.Secret {
	data := map[string][]byte{}
	for index, item := range workload.Spec.Env {
		if item.Secret {
			data[envKey(index)] = []byte(item.Value.Reveal())
		}
	}
	for index, item := range workload.Spec.Files {
		if item.Secret {
			data[fileKey(index)] = []byte(item.Content.Reveal())
		}
	}
	if len(data) == 0 {
		return nil
	}
	return &corev1.Secret{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: metav1.ObjectMeta{
			Name: configName(workload, owner), Namespace: workload.Namespace(), Labels: versionLabels(workload),
			OwnerReferences: []metav1.OwnerReference{ownerReference(owner)},
		},
		Immutable: ptr.To(true), Type: corev1.SecretTypeOpaque, Data: data,
	}
}

// serviceManifest は、ポートのある Workload の Service を組み立てる。ポートが無ければ nil(作らない)。
func serviceManifest(workload model.Workload, owner *appsv1.Deployment) *corev1.Service {
	if len(workload.Spec.Ports) == 0 {
		return nil
	}
	return serviceWithPorts(workload, owner, servicePorts(workload))
}

// servicePorts は、新しい版のポートを、Service のポートにする。
// ポートには protocol と番号の名前(portName)を付け、targetPort も同じ名前にする。
// 番号にすると、番号を変えるデプロイの間に、旧い Instance へ届かなくなるため。
func servicePorts(workload model.Workload) []corev1.ServicePort {
	ports := make([]corev1.ServicePort, 0, len(workload.Spec.Ports))
	for _, port := range workload.Spec.Ports {
		name := portName(port.Protocol, port.Number)
		ports = append(ports, corev1.ServicePort{
			Name: name, Port: int32(port.Number), Protocol: transport(port.Protocol), TargetPort: intstr.FromString(name),
		})
	}
	return ports
}

// serviceWithPorts は、Workload の Service を、与えられたポートで組み立てる。
func serviceWithPorts(workload model.Workload, owner *appsv1.Deployment, ports []corev1.ServicePort) *corev1.Service {
	return &corev1.Service{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Service"},
		ObjectMeta: metav1.ObjectMeta{
			Name: workload.Name, Namespace: workload.Namespace(), Labels: workloadLabels(workload.Ref()),
			OwnerReferences: []metav1.OwnerReference{ownerReference(owner)},
		},
		Spec: corev1.ServiceSpec{
			Type:     corev1.ServiceTypeClusterIP,
			Selector: map[string]string{sharedmodel.LabelWorkloadID: workload.ID.String()},
			Ports:    ports,
		},
	}
}
