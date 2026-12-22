package cluster

import (
	"context"
	"fmt"
	"log/slog"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/model"
)

// replaceDeployment は、Deployment を読み直して、あるべき姿に置き換える。
//
// ConfigMap と Secret と Service を作る間に、Deployment の controller が status を更新して resourceVersion が進むので、
// 置き換える直前に読み直す。ただし、決めたときと同じ Deployment(UID)で、他から中身を変えられていない(世代が同じ)ことを
// 確かめる。違えば、古い判断で上書きせず、失敗にして次の回でやり直す。
// 読み直したときの resourceVersion が付くので、その後に変えられても Conflict で失敗し、上書きしない。
func (client *Client) replaceDeployment(ctx context.Context, ref model.WorkloadRef, decided deploymentIdentity, desired *appsv1.Deployment) error {
	api := client.Clientset().AppsV1().Deployments(ref.Namespace())
	fresh, err := api.Get(ctx, ref.Name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("Deployment の取得: %w", err)
	}
	if err := checkOwner(fresh, ref); err != nil {
		return err
	}
	if identityOf(fresh) != decided {
		return fmt.Errorf("Deployment %s: %w", ref.Name, ErrDeploymentChanged)
	}
	updated := fresh.DeepCopy()
	mergeMeta(&updated.ObjectMeta, desired.ObjectMeta)
	// 手で変えられた項目も戻すため、spec 全体を置き換える。selector だけは Kubernetes が変更を拒むので、今のものを残す
	selector := fresh.Spec.Selector
	updated.Spec = *desired.Spec.DeepCopy()
	updated.Spec.Selector = selector
	if _, err := api.Update(ctx, updated, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("Deployment の置き換え: %w", err)
	}
	slog.InfoContext(ctx, "Deployment を置き換えました", "workload_id", ref.ID.String(), "tenant_id", ref.TenantID.String())
	return nil
}
