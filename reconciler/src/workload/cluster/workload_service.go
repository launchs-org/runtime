package cluster

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	basemanifest "github.com/launchs-org/reconciler/base/manifest"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/workload/model"
)

// ensureService は、ポートのある Workload の Service を、無ければ作り、違えば置き換える。
//
// 入れ替えが終わるまでは、新しい版のポートに、古い版のポート(plan.kept。Deployment の注釈と、今のひな形から決める)を足した形にする。
// 古い Instance が、古い番号で受け続けられるようにするため。今の Service のポートは読まないので、手で消されたり、
// 失敗が続いたりしても、古い版のポートを忘れない。終わったら、新しい版のポートだけにそろえる。
// ポートの無い版になったときも、入れ替えが終わってから、この Workload の Service を消す(届かない Service を残さないため)。
// 同じ名前の、この Workload のものでない Service には触らない。
func (client *Client) ensureService(ctx context.Context, workload model.Workload, owner *appsv1.Deployment, plan servingPlan) error {
	wanted := servicePorts(workload)
	ports := rolloutPorts(wanted, plan.kept)
	api := client.Clientset().CoreV1().Services(workload.Namespace())
	existing, err := api.Get(ctx, workload.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		if len(ports) == 0 {
			return nil
		}
		if _, err := api.Create(ctx, serviceWithPorts(workload, owner, ports), metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("Service の作成: %w", err)
		}
		slog.InfoContext(ctx, "Service を作りました", "workload_id", workload.ID.String(), "name", workload.Name)
		return nil
	}
	if err != nil {
		return fmt.Errorf("Service の取得: %w", err)
	}
	if !workload.ID.OwnedBy(existing.Labels) {
		if len(wanted) == 0 {
			return nil // 消す対象でも、他の Workload のものは触らない(古い版のポートを足すだけのときも、ぶつかりは新しい版のポートがあるときだけ)
		}
		return fmt.Errorf("Service %s: %w", workload.Name, ErrNotOwned)
	}
	if len(wanted) == 0 && plan.finished {
		return client.removeService(ctx, existing)
	}
	if len(ports) == 0 {
		return nil
	}
	desired := serviceWithPorts(workload, owner, ports)
	if !serviceDrifted(existing, desired) {
		return nil
	}
	updated := existing.DeepCopy()
	basemanifest.MergeMeta(&updated.ObjectMeta, desired.ObjectMeta)
	updated.OwnerReferences = desired.OwnerReferences
	// type と externalIPs も戻す(NodePort や LoadBalancer にされると、クラスタの外から届いてしまうため)。
	// clusterIP などの Kubernetes が決めた項目は、今のものを残す
	updated.Spec.Type = desired.Spec.Type
	updated.Spec.Selector = desired.Spec.Selector
	updated.Spec.Ports = desired.Spec.Ports
	updated.Spec.ExternalIPs = nil
	if _, err := api.Update(ctx, updated, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("Service の置き換え: %w", err)
	}
	slog.InfoContext(ctx, "Service を置き換えました", "workload_id", workload.ID.String(), "name", workload.Name)
	return nil
}

// serviceDrifted は、Service の、こちらが決める項目が、あるべき姿と違うかを返す。
// 比べるのは type、selector、ポート、externalIPs、持ち主。Kubernetes が埋める項目(clusterIP など)を
// 比べると、毎回違うと判断して更新し続けるので比べない。ポートの nodePort は、ClusterIP に戻したとき消えている必要があるので比べる。
func serviceDrifted(existing, desired *corev1.Service) bool {
	if existing.Spec.Type != desired.Spec.Type || len(existing.Spec.ExternalIPs) > 0 ||
		len(existing.Spec.Selector) != len(desired.Spec.Selector) || len(existing.Spec.Ports) != len(desired.Spec.Ports) {
		return true
	}
	for key, value := range desired.Spec.Selector {
		if existing.Spec.Selector[key] != value {
			return true
		}
	}
	for index, want := range desired.Spec.Ports {
		if portDrifted(existing.Spec.Ports[index], want) {
			return true
		}
	}
	return !slices.EqualFunc(existing.OwnerReferences, desired.OwnerReferences, func(have, want metav1.OwnerReference) bool {
		return have.UID == want.UID && have.Name == want.Name && have.Kind == want.Kind && ptrTrue(have.Controller) && ptrTrue(have.BlockOwnerDeletion)
	})
}

// portDrifted は、Service のポートの、こちらが決める項目(と、あってはならない nodePort)が違うかを返す。
func portDrifted(have, want corev1.ServicePort) bool {
	return have.Name != want.Name || have.Port != want.Port || have.TargetPort != want.TargetPort || have.Protocol != want.Protocol || have.NodePort != 0
}

// ptrTrue は、*bool が true を指すかを返す。
func ptrTrue(value *bool) bool {
	return value != nil && *value
}

// removeService は、入れ替えが終わった後で、ポートの無い版の Workload の Service を消す。
// 持ち主を確かめるのは呼ぶ側(ensureService)で、他の人のものを消さないため。
// UID と resourceVersion を条件に付けるのは、読んだ後で作り直された別の Service や、手で変えられた Service を、古い判断で消さないため。
func (client *Client) removeService(ctx context.Context, existing *corev1.Service) error {
	if existing.DeletionTimestamp != nil {
		return nil
	}
	api := client.Clientset().CoreV1().Services(existing.Namespace)
	options := metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &existing.UID, ResourceVersion: &existing.ResourceVersion}}
	err := api.Delete(ctx, existing.Name, options)
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("Service の削除: %w", err)
	}
	slog.InfoContext(ctx, "ポートが無くなったので Service を削除しました", "name", existing.Name, "namespace", existing.Namespace)
	return nil
}
