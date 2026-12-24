package cluster

import (
	"context"
	"fmt"
	"log/slog"

	basemanifest "github.com/launchs-org/reconciler/base/manifest"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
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
	basemanifest.MergeMeta(&updated.ObjectMeta, desired.ObjectMeta)
	// 古い版のポートが無いときは、前の注釈を残さない(置き換えのたびに、あるべき値にそろえるため)
	if _, wanted := desired.Annotations[sharedmodel.AnnotationServingPorts]; !wanted {
		delete(updated.Annotations, sharedmodel.AnnotationServingPorts)
	}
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

// rolloutFinished は、入れ替えが終わったかを返す。
// Deployment の controller が最新の世代を見て、Pod のひな形が今の版(送ったハッシュ)で、更新済み、準備できた、全体の数が、
// すべて Deployment 自身の replicas に等しいとき。古い Pod が残っている間は、Service の古いポートも、古い版の設定も、まだ要るので、
// 消してよいかの判断(ポートの片付け、ConfigMap と Secret を作り直すか)に使う。
// 比べる相手を、これから置き換える count ではなく、今の replicas にするのは、台数だけを変える回(特に減らす回)を、
// 入れ替えの途中と見なして、要らない ConfigMap と Secret の作り直し(復号)を試さないため。台数の違いは、別に見つけて直す。
func rolloutFinished(existing *appsv1.Deployment, hash string) bool {
	status := existing.Status
	replicas := actualReplicas(existing)
	return existing.Annotations[sharedmodel.AnnotationManifestHash] == hash &&
		status.ObservedGeneration >= existing.Generation &&
		int(status.UpdatedReplicas) == replicas && int(status.AvailableReplicas) == replicas && int(status.Replicas) == replicas
}

// recordServing は、入れ替えが終わった版のポートを、注釈だけ更新して記録する(spec は変えないので、世代は増えない)。
// 読んだ Deployment の resourceVersion 付きで更新し、その後に変えられていたら(Conflict)、上書きせず次の回に任せる。
// 次の回に同じ判断をやり直すだけなので、失敗にしない。
func (client *Client) recordServing(ctx context.Context, ref model.WorkloadRef, existing *appsv1.Deployment, plan servingPlan) error {
	updated := existing.DeepCopy()
	updated.Annotations[sharedmodel.AnnotationServingPorts] = plan.carriedValue
	_, err := client.Clientset().AppsV1().Deployments(ref.Namespace()).Update(ctx, updated, metav1.UpdateOptions{})
	if apierrors.IsConflict(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("ポートの注釈の更新: %w", err)
	}
	slog.InfoContext(ctx, "入れ替えが終わった版のポートを記録しました", "workload_id", ref.ID.String(), "tenant_id", ref.TenantID.String())
	return nil
}
