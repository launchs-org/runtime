package cluster

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// ErrNotOwned は、同じ名前のものがあるが、この Workload のものではない(launchs.org/workload-id が違う)ことを表す。
// 他のものを、黙って自分のものにも、消しもしないための安全網。
var ErrNotOwned = errors.New("この Workload のものではありません")

// ErrWorkloadTerminating は、Deployment を消している途中で、まだ作り直せないことを表す。消え終わったら次の回で作る。
var ErrWorkloadTerminating = errors.New("Deployment を消している途中です")

// ownedByWorkload は、ラベルが、実行基盤が作ったこの Workload のものを示すかを返す。
func ownedByWorkload(labels map[string]string, ref model.WorkloadRef) bool {
	return labels[sharedmodel.LabelManagedBy] == sharedmodel.ManagedByValue && labels[sharedmodel.LabelWorkloadID] == ref.ID.String()
}

// ApplyWorkload は、Workload の Deployment、ConfigMap、Secret、Service を、あるべき姿にそろえる。
//
// 作る順番(dev-docs/rbac.md):
//  1. Deployment を replicas 0、ハッシュの注釈なしで作る(持ち主の UID を得るため。Pod はまだ起動しない)
//  2. その UID を持ち主にして ConfigMap と Secret を作る
//  3. Service を作る
//  4. Deployment を、あるべき姿(replicas は count、ハッシュ付き)に置き換える
//
// 途中で落ちても、ハッシュの注釈が無いので、次の回は 2 から続けられる。既にあって違うとき(ハッシュか replicas)も、
// 先に ConfigMap と Secret を作ってから置き換える。違いが無ければ、読むだけで何も書かない。
func (client *Client) ApplyWorkload(ctx context.Context, workload model.Workload, stillWanted model.CreateGuard) error {
	api := client.Clientset().AppsV1().Deployments(workload.Namespace())
	existing, err := api.Get(ctx, workload.Name, metav1.GetOptions{})
	switch {
	case apierrors.IsNotFound(err):
		existing, err = client.createDeployment(ctx, workload, stillWanted)
		if err != nil || existing == nil {
			return err
		}
	case err != nil:
		return fmt.Errorf("Deployment の取得: %w", err)
	default:
		if err := checkOwner(existing, workload.Ref()); err != nil {
			return err
		}
	}

	desired := deploymentManifest(workload, client.runtimeClass, workload.Count)
	hash, err := manifestHash(desired)
	if err != nil {
		return err
	}
	if existing.Annotations[sharedmodel.AnnotationManifestHash] == hash && actualReplicas(existing) == workload.Count {
		return client.ensureService(ctx, workload, existing)
	}
	if err := client.createConfig(ctx, workload, existing); err != nil {
		return err
	}
	if err := client.ensureService(ctx, workload, existing); err != nil {
		return err
	}
	desired.ObjectMeta = withHash(desired.ObjectMeta, hash)
	// ConfigMap と Secret と Service を作る間に、Deployment の controller が status を更新して resourceVersion が進んでいるので、
	// 置き換える直前に読み直す(作った直後の置き換えが毎回 Conflict になり、1回待たされるのを減らすため。
	// それでも先に変えられていれば、Conflict で失敗し、上書きしない)
	fresh, err := api.Get(ctx, workload.Name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("Deployment の取得: %w", err)
	}
	if err := checkOwner(fresh, workload.Ref()); err != nil {
		return err
	}
	return client.replaceDeployment(ctx, fresh, desired)
}

// checkOwner は、Deployment がこの Workload のもので、消している途中でないことを確かめる。
func checkOwner(deployment *appsv1.Deployment, ref model.WorkloadRef) error {
	if !ownedByWorkload(deployment.Labels, ref) {
		return fmt.Errorf("Deployment %s: %w", ref.Name, ErrNotOwned)
	}
	if deployment.DeletionTimestamp != nil {
		return fmt.Errorf("Deployment %s: %w", ref.Name, ErrWorkloadTerminating)
	}
	return nil
}

// actualReplicas は、Deployment の replicas の今の値を返す(kubectl scale で変えられていても気づくため)。
func actualReplicas(deployment *appsv1.Deployment) int {
	if deployment.Spec.Replicas == nil {
		return 1 // Kubernetes の既定値
	}
	return int(*deployment.Spec.Replicas)
}

// createDeployment は、Deployment を replicas 0 で作る。作ってよいかは、作る直前に stillWanted で確かめる。
// 作ってはいけないなら nil を返す(失敗ではない)。同時に作られていたら、そのものを読んで使う。
func (client *Client) createDeployment(ctx context.Context, workload model.Workload, stillWanted model.CreateGuard) (*appsv1.Deployment, error) {
	wanted, err := stillWanted(ctx)
	if err != nil {
		return nil, fmt.Errorf("作る前の確認: %w", err)
	}
	if !wanted {
		slog.InfoContext(ctx, "行が消えたか削除中なので、Deployment を作りません", "workload_id", workload.ID.String())
		return nil, nil
	}
	api := client.Clientset().AppsV1().Deployments(workload.Namespace())
	created, err := api.Create(ctx, deploymentManifest(workload, client.runtimeClass, 0), metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		found, getErr := api.Get(ctx, workload.Name, metav1.GetOptions{})
		if getErr != nil {
			return nil, fmt.Errorf("Deployment の取得: %w", getErr)
		}
		return found, checkOwner(found, workload.Ref())
	}
	if err != nil {
		return nil, fmt.Errorf("Deployment の作成: %w", err)
	}
	slog.InfoContext(ctx, "Deployment を作りました", "workload_id", workload.ID.String(), "tenant_id", workload.TenantID.String())
	return created, nil
}

// createConfig は、今の版の ConfigMap と Secret を、Deployment を持ち主にして作る。
// 読まずに作り、AlreadyExists は「作ってある」とみなして続ける(中身は immutable で、同じ版なら同じ中身。
// 読む権限を与えないための決まり。dev-docs/rbac.md)。
func (client *Client) createConfig(ctx context.Context, workload model.Workload, owner *appsv1.Deployment) error {
	if configMap := configMapManifest(workload, owner); configMap != nil {
		_, err := client.Clientset().CoreV1().ConfigMaps(workload.Namespace()).Create(ctx, configMap, metav1.CreateOptions{})
		if err != nil && !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("ConfigMap の作成: %w", err)
		}
	}
	if secretValue := secretManifest(workload, owner); secretValue != nil {
		_, err := client.Clientset().CoreV1().Secrets(workload.Namespace()).Create(ctx, secretValue, metav1.CreateOptions{})
		if err != nil && !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("Secret の作成: %w", err)
		}
	}
	return nil
}

// replaceDeployment は、読んだ Deployment に、あるべき姿を重ねて置き換える。
// 読んだときの resourceVersion が付いているので、先に変えられていたら Conflict で失敗し、上書きしない(次の回でやり直す)。
func (client *Client) replaceDeployment(ctx context.Context, existing, desired *appsv1.Deployment) error {
	updated := existing.DeepCopy()
	mergeMeta(&updated.ObjectMeta, desired.ObjectMeta)
	updated.Spec.Replicas = desired.Spec.Replicas
	updated.Spec.RevisionHistoryLimit = desired.Spec.RevisionHistoryLimit
	updated.Spec.Template = desired.Spec.Template
	if _, err := client.Clientset().AppsV1().Deployments(existing.Namespace).Update(ctx, updated, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("Deployment の置き換え: %w", err)
	}
	slog.InfoContext(ctx, "Deployment を置き換えました", "workload_id", desired.Labels[sharedmodel.LabelWorkloadID])
	return nil
}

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
	if !ownedByWorkload(existing.Labels, ref) {
		return fmt.Errorf("Deployment %s: %w", ref.Name, ErrNotOwned)
	}
	if existing.DeletionTimestamp != nil {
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

// ensureService は、ポートのある Workload の Service を、無ければ作り、違えば置き換える。ポートが無ければ何もしない。
// 同じ名前の、この Workload のものでない Service には触らない。
func (client *Client) ensureService(ctx context.Context, workload model.Workload, owner *appsv1.Deployment) error {
	desired := serviceManifest(workload, owner)
	if desired == nil {
		return nil
	}
	api := client.Clientset().CoreV1().Services(workload.Namespace())
	existing, err := api.Get(ctx, workload.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		if _, err := api.Create(ctx, desired, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("Service の作成: %w", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("Service の取得: %w", err)
	}
	if !ownedByWorkload(existing.Labels, workload.Ref()) {
		return fmt.Errorf("Service %s: %w", workload.Name, ErrNotOwned)
	}
	if sameService(existing, desired) {
		return nil
	}
	updated := existing.DeepCopy()
	mergeMeta(&updated.ObjectMeta, desired.ObjectMeta)
	updated.Spec.Selector = desired.Spec.Selector
	updated.Spec.Ports = desired.Spec.Ports
	if _, err := api.Update(ctx, updated, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("Service の置き換え: %w", err)
	}
	return nil
}

// servicePortKey は、Service のポートのうち、こちらが決める項目。
// Kubernetes が埋める項目(nodePort など)を比べると、毎回違うと判断して更新し続けるので、決める項目だけを比べる。
type servicePortKey struct {
	name       string
	port       int32
	targetPort string
	protocol   corev1.Protocol
}

// sameService は、Service の、こちらが決める項目(selector とポート)が同じかを返す。
func sameService(existing, desired *corev1.Service) bool {
	if len(existing.Spec.Selector) != len(desired.Spec.Selector) || len(existing.Spec.Ports) != len(desired.Spec.Ports) {
		return false
	}
	for key, value := range desired.Spec.Selector {
		if existing.Spec.Selector[key] != value {
			return false
		}
	}
	for index, want := range desired.Spec.Ports {
		if portKey(existing.Spec.Ports[index]) != portKey(want) {
			return false
		}
	}
	return true
}

// portKey は、Service のポートから、比べる項目を取り出す。
func portKey(port corev1.ServicePort) servicePortKey {
	return servicePortKey{name: port.Name, port: port.Port, targetPort: port.TargetPort.String(), protocol: port.Protocol}
}
