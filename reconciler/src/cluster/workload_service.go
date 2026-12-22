package cluster

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/model"
)

// ensureService は、ポートのある Workload の Service を、無ければ作り、違えば置き換える。
// ポートの無い版になったときは、この Workload の Service を消す(届かない Service を残さないため)。
// 同じ名前の、この Workload のものでない Service には触らない。
func (client *Client) ensureService(ctx context.Context, workload model.Workload, owner *appsv1.Deployment) error {
	desired := serviceManifest(workload, owner)
	if desired == nil {
		return client.removeService(ctx, workload.Ref())
	}
	api := client.Clientset().CoreV1().Services(workload.Namespace())
	existing, err := api.Get(ctx, workload.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		if _, err := api.Create(ctx, desired, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("Service の作成: %w", err)
		}
		slog.InfoContext(ctx, "Service を作りました", "workload_id", workload.ID.String(), "name", workload.Name)
		return nil
	}
	if err != nil {
		return fmt.Errorf("Service の取得: %w", err)
	}
	if !workload.ID.OwnedBy(existing.Labels) {
		return fmt.Errorf("Service %s: %w", workload.Name, ErrNotOwned)
	}
	if !serviceDrifted(existing, desired) {
		return nil
	}
	updated := existing.DeepCopy()
	mergeMeta(&updated.ObjectMeta, desired.ObjectMeta)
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

// removeService は、ポートの無い版になった Workload の Service を消す。無ければ何もしない。
// 同じ名前でも、この Workload のものでなければ(workload-id のラベルが違えば)消さない。他の人のものを消さないため。
// UID を条件に付けるのは、読んだ後で作り直された別の Service を消さないため。
func (client *Client) removeService(ctx context.Context, ref model.WorkloadRef) error {
	api := client.Clientset().CoreV1().Services(ref.Namespace())
	existing, err := api.Get(ctx, ref.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("Service の取得: %w", err)
	}
	if !ref.ID.OwnedBy(existing.Labels) || existing.DeletionTimestamp != nil {
		return nil
	}
	options := metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &existing.UID}}
	if err := api.Delete(ctx, ref.Name, options); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("Service の削除: %w", err)
	}
	slog.InfoContext(ctx, "ポートが無くなったので Service を削除しました", "workload_id", ref.ID.String(), "name", ref.Name)
	return nil
}
