package cluster

import (
	"context"
	"errors"
	"fmt"
	"maps"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// ErrNamespaceTerminating は、namespace を消している途中で、中に作れないことを表す。
// 消え終わると作り直せるので、次の回でやり直す。
var ErrNamespaceTerminating = errors.New("namespace を消している途中です")

// ErrNotManaged は、実行基盤が作ったものでない namespace を消そうとしたことを表す。
// 名前がぶつかっても、他のものを消さないための安全網。
var ErrNotManaged = errors.New("実行基盤が作った namespace ではありません")

// managedObject は、1種類の Kubernetes のものを「あるべき姿」にそろえる操作。
// 種類ごとに型が違うので、読む、作る、置き換えるを関数で持ち、そろえる手順は共通にする。
type managedObject struct {
	kind        string
	desiredHash string
	// get は今あるものの manifest のハッシュを返す。無ければ found が false。
	get func(ctx context.Context) (hash string, found bool, err error)
	// create は新しく作る。
	create func(ctx context.Context) error
	// update は、get で読んだものに、あるべき姿を重ねて置き換える(resourceVersion 付き)。
	update func(ctx context.Context) error
}

// ensure は、無ければ作り、あっても manifest のハッシュが違えば置き換える。同じなら何もしない。
// 二重のリーダーが同時に作っても壊れないよう、作るときの AlreadyExists は「作ってある」とみなす。
func (item managedObject) ensure(ctx context.Context) error {
	hash, found, err := item.get(ctx)
	if err != nil {
		return fmt.Errorf("%s の取得: %w", item.kind, err)
	}
	if !found {
		if err := item.create(ctx); err != nil && !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("%s の作成: %w", item.kind, err)
		}
		return nil
	}
	if hash == item.desiredHash {
		return nil
	}
	if err := item.update(ctx); err != nil {
		return fmt.Errorf("%s の置き換え: %w", item.kind, err)
	}
	return nil
}

// withHash は、manifest のハッシュを注釈に書いたメタ情報を返す(元の manifest は変えない)。
func withHash(meta metav1.ObjectMeta, hash string) metav1.ObjectMeta {
	annotated := *meta.DeepCopy()
	annotated.Annotations = map[string]string{sharedmodel.AnnotationManifestHash: hash}
	return annotated
}

// mergeMeta は、あるべき姿のラベルと注釈を、今あるものに重ねる。
// Kubernetes が付けたラベル(kubernetes.io/metadata.name など)を消さないよう、置き換えずに重ねる。
func mergeMeta(existing *metav1.ObjectMeta, desired metav1.ObjectMeta) {
	if existing.Labels == nil {
		existing.Labels = map[string]string{}
	}
	if existing.Annotations == nil {
		existing.Annotations = map[string]string{}
	}
	maps.Copy(existing.Labels, desired.Labels)
	maps.Copy(existing.Annotations, desired.Annotations)
}

// Apply は、Tenant の namespace、ResourceQuota、NetworkPolicy を、あるべき姿にそろえる。
// 作る順番は namespace が先(中のものは namespace が無いと作れない)。
func (client *Client) Apply(ctx context.Context, tenant model.Tenant, rules model.NetworkRules) error {
	if err := client.ensureNamespace(ctx, tenant); err != nil {
		return err
	}
	if err := client.ensureResourceQuota(ctx, tenant); err != nil {
		return err
	}
	return client.ensureNetworkPolicy(ctx, tenant, rules)
}

// ensureNamespace は namespace をそろえる。消している途中なら、ErrNamespaceTerminating を返す。
func (client *Client) ensureNamespace(ctx context.Context, tenant model.Tenant) error {
	api := client.Clientset().CoreV1().Namespaces()
	desired := namespaceManifest(tenant)
	hash, err := manifestHash(desired)
	if err != nil {
		return err
	}
	desired.ObjectMeta = withHash(desired.ObjectMeta, hash)
	var existing *corev1.Namespace
	return managedObject{
		kind: "namespace", desiredHash: hash,
		get: func(ctx context.Context) (string, bool, error) {
			found, err := api.Get(ctx, desired.Name, metav1.GetOptions{})
			if apierrors.IsNotFound(err) {
				return "", false, nil
			}
			if err != nil {
				return "", false, err
			}
			if found.Status.Phase == corev1.NamespaceTerminating {
				return "", false, ErrNamespaceTerminating
			}
			existing = found
			return found.Annotations[sharedmodel.AnnotationManifestHash], true, nil
		},
		create: func(ctx context.Context) error {
			_, err := api.Create(ctx, desired, metav1.CreateOptions{})
			return err
		},
		update: func(ctx context.Context) error {
			mergeMeta(&existing.ObjectMeta, desired.ObjectMeta)
			_, err := api.Update(ctx, existing, metav1.UpdateOptions{})
			return err
		},
	}.ensure(ctx)
}

// ensureResourceQuota は ResourceQuota をそろえる。
func (client *Client) ensureResourceQuota(ctx context.Context, tenant model.Tenant) error {
	api := client.Clientset().CoreV1().ResourceQuotas(tenant.Namespace())
	desired := resourceQuotaManifest(tenant)
	hash, err := manifestHash(desired)
	if err != nil {
		return err
	}
	desired.ObjectMeta = withHash(desired.ObjectMeta, hash)
	var existing *corev1.ResourceQuota
	return managedObject{
		kind: "ResourceQuota", desiredHash: hash,
		get: func(ctx context.Context) (string, bool, error) {
			found, err := api.Get(ctx, desired.Name, metav1.GetOptions{})
			if apierrors.IsNotFound(err) {
				return "", false, nil
			}
			if err != nil {
				return "", false, err
			}
			existing = found
			return found.Annotations[sharedmodel.AnnotationManifestHash], true, nil
		},
		create: func(ctx context.Context) error {
			_, err := api.Create(ctx, desired, metav1.CreateOptions{})
			return err
		},
		update: func(ctx context.Context) error {
			mergeMeta(&existing.ObjectMeta, desired.ObjectMeta)
			existing.Spec = desired.Spec
			_, err := api.Update(ctx, existing, metav1.UpdateOptions{})
			return err
		},
	}.ensure(ctx)
}

// ensureNetworkPolicy は NetworkPolicy をそろえる。
func (client *Client) ensureNetworkPolicy(ctx context.Context, tenant model.Tenant, rules model.NetworkRules) error {
	api := client.Clientset().NetworkingV1().NetworkPolicies(tenant.Namespace())
	desired := networkPolicyManifest(tenant, rules)
	hash, err := manifestHash(desired)
	if err != nil {
		return err
	}
	desired.ObjectMeta = withHash(desired.ObjectMeta, hash)
	var existing *networkingv1.NetworkPolicy
	return managedObject{
		kind: "NetworkPolicy", desiredHash: hash,
		get: func(ctx context.Context) (string, bool, error) {
			found, err := api.Get(ctx, desired.Name, metav1.GetOptions{})
			if apierrors.IsNotFound(err) {
				return "", false, nil
			}
			if err != nil {
				return "", false, err
			}
			existing = found
			return found.Annotations[sharedmodel.AnnotationManifestHash], true, nil
		},
		create: func(ctx context.Context) error {
			_, err := api.Create(ctx, desired, metav1.CreateOptions{})
			return err
		},
		update: func(ctx context.Context) error {
			mergeMeta(&existing.ObjectMeta, desired.ObjectMeta)
			existing.Spec = desired.Spec
			_, err := api.Update(ctx, existing, metav1.UpdateOptions{})
			return err
		},
	}.ensure(ctx)
}

// Delete は Tenant の namespace を消す。中の ResourceQuota と NetworkPolicy も、namespace と一緒に消える。
// すでに無いか、消している途中なら何もしない。
// 実行基盤の印(managed-by)が無い namespace は消さない。名前がぶつかっても、他のものを消さないため。
func (client *Client) Delete(ctx context.Context, tenant model.Tenant) error {
	api := client.Clientset().CoreV1().Namespaces()
	found, err := api.Get(ctx, tenant.Namespace(), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("namespace の取得: %w", err)
	}
	if found.Labels[sharedmodel.LabelManagedBy] != sharedmodel.ManagedByValue {
		return fmt.Errorf("namespace %s: %w", tenant.Namespace(), ErrNotManaged)
	}
	if found.DeletionTimestamp != nil {
		return nil
	}
	// 消えている途中で消えた場合(NotFound)は、目的が果たせているので失敗にしない
	if err := api.Delete(ctx, tenant.Namespace(), metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("namespace の削除: %w", err)
	}
	return nil
}
