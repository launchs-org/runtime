package cluster

import (
	"context"
	"fmt"
	"log/slog"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/model"
)

// DeleteWorkload は、Workload の Deployment を Foreground で消す。ConfigMap、Secret、Service は持ち主が消えると一緒に消える。
// 無ければ何もしない。この Workload のものでなければ触らない。UID を条件に付けるのは、読んだ後で作り直された別のものを消さないため。
func (client *Client) DeleteWorkload(ctx context.Context, ref model.WorkloadRef) error {
	api := client.Clientset().AppsV1().Deployments(ref.Namespace())
	existing, err := api.Get(ctx, ref.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("Deployment の取得: %w", err)
	}
	if !ref.ID.OwnedBy(existing.Labels) {
		return fmt.Errorf("Deployment %s: %w", ref.Name, ErrNotOwned)
	}
	if existing.DeletionTimestamp != nil {
		return nil
	}
	// Route を付け替えてすぐ消されたとき、Ingress がまだ古い向け先を指していることがある(付け替えの反映が失敗した回など)。
	// 先に消すと外から届かなくなるので、入口が変わるか消えるまで待つ
	routed, err := client.routedTo(ctx, ref.Namespace(), ref.Name)
	if err != nil {
		return err
	}
	if routed {
		slog.InfoContext(ctx, "まだ Ingress が指しているので、Workload を消すのを次の回に回します", "workload_id", ref.ID.String(), "tenant_id", ref.TenantID.String())
		return nil
	}
	policy := metav1.DeletePropagationForeground
	options := metav1.DeleteOptions{PropagationPolicy: &policy, Preconditions: &metav1.Preconditions{UID: &existing.UID}}
	if err := api.Delete(ctx, ref.Name, options); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("Deployment の削除: %w", err)
	}
	slog.InfoContext(ctx, "Deployment の削除を指示しました", "workload_id", ref.ID.String(), "tenant_id", ref.TenantID.String())
	return nil
}
