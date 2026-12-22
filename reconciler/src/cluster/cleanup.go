package cluster

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// managedPage は、一覧を1回に読む件数。一度に全部を読んで、API サーバーに負荷をかけないため。
const managedPage = 500

// managedAPI は、種類ごとの、一覧の読み方と消し方。
type managedAPI struct {
	kind   model.ManagedKind
	label  string // DB の行の ID が入るラベル
	list   func(ctx context.Context, options metav1.ListOptions) (runtime.Object, error)
	remove func(ctx context.Context, namespace, name string, options metav1.DeleteOptions) error
}

// asObject は、種類ごとの List の戻り値を、共通の形にそろえる。
func asObject[List runtime.Object](list List, err error) (runtime.Object, error) { return list, err }

// managedAPIs は、片付けの対象になる種類を返す。
func (client *Client) managedAPIs() []managedAPI {
	core, apps, batch, network := client.Clientset().CoreV1(), client.Clientset().AppsV1(), client.Clientset().BatchV1(), client.Clientset().NetworkingV1()
	return []managedAPI{
		{model.ManagedTenant, sharedmodel.LabelTenantID,
			func(ctx context.Context, options metav1.ListOptions) (runtime.Object, error) {
				return asObject(core.Namespaces().List(ctx, options))
			}, func(ctx context.Context, _, name string, options metav1.DeleteOptions) error {
				return core.Namespaces().Delete(ctx, name, options)
			}},
		{model.ManagedLongRunning, sharedmodel.LabelWorkloadID,
			func(ctx context.Context, options metav1.ListOptions) (runtime.Object, error) {
				return asObject(apps.Deployments("").List(ctx, options))
			}, func(ctx context.Context, namespace, name string, options metav1.DeleteOptions) error {
				return apps.Deployments(namespace).Delete(ctx, name, options)
			}},
		{model.ManagedJob, sharedmodel.LabelWorkloadID,
			func(ctx context.Context, options metav1.ListOptions) (runtime.Object, error) {
				return asObject(batch.Jobs("").List(ctx, options))
			}, func(ctx context.Context, namespace, name string, options metav1.DeleteOptions) error {
				return batch.Jobs(namespace).Delete(ctx, name, options)
			}},
		{model.ManagedService, sharedmodel.LabelWorkloadID,
			func(ctx context.Context, options metav1.ListOptions) (runtime.Object, error) {
				return asObject(core.Services("").List(ctx, options))
			}, func(ctx context.Context, namespace, name string, options metav1.DeleteOptions) error {
				return core.Services(namespace).Delete(ctx, name, options)
			}},
		{model.ManagedVolume, sharedmodel.LabelVolumeID,
			func(ctx context.Context, options metav1.ListOptions) (runtime.Object, error) {
				return asObject(core.PersistentVolumeClaims("").List(ctx, options))
			}, func(ctx context.Context, namespace, name string, options metav1.DeleteOptions) error {
				return core.PersistentVolumeClaims(namespace).Delete(ctx, name, options)
			}},
		{model.ManagedRoute, sharedmodel.LabelRouteID,
			func(ctx context.Context, options metav1.ListOptions) (runtime.Object, error) {
				return asObject(network.Ingresses("").List(ctx, options))
			}, func(ctx context.Context, namespace, name string, options metav1.DeleteOptions) error {
				return network.Ingresses(namespace).Delete(ctx, name, options)
			}},
	}
}

// ListManaged は、印(managed-by)の付いたものを、全 namespace から読む。
// 消している途中のものと、持ち主の付いたもの(持ち主と一緒に消える)は除く。
func (client *Client) ListManaged(ctx context.Context) ([]model.ManagedObject, error) {
	var objects []model.ManagedObject
	for _, api := range client.managedAPIs() {
		options := metav1.ListOptions{LabelSelector: sharedmodel.LabelManagedBy + "=" + sharedmodel.ManagedByValue, Limit: managedPage}
		for {
			list, err := api.list(ctx, options)
			if err != nil {
				return nil, fmt.Errorf("%s の一覧の取得: %w", api.kind, err)
			}
			err = meta.EachListItem(list, func(item runtime.Object) error {
				object, err := meta.Accessor(item)
				if err != nil {
					return err
				}
				if object.GetDeletionTimestamp() == nil && len(object.GetOwnerReferences()) == 0 {
					objects = append(objects, model.ManagedObject{
						Kind: api.kind, Namespace: object.GetNamespace(), Name: object.GetName(), UID: string(object.GetUID()), OwnerID: object.GetLabels()[api.label],
					})
				}
				return nil
			})
			if err != nil {
				return nil, fmt.Errorf("%s の一覧の読み取り: %w", api.kind, err)
			}
			page, err := meta.ListAccessor(list)
			if err != nil {
				return nil, fmt.Errorf("%s の一覧の読み取り: %w", api.kind, err)
			}
			if options.Continue = page.GetContinue(); options.Continue == "" {
				break
			}
		}
	}
	return objects, nil
}

// DeleteManaged は、読んだときと同じもの(UID)だけを消す。もう無いか、別のものに替わっていれば何もしない。
func (client *Client) DeleteManaged(ctx context.Context, object model.ManagedObject) error {
	uid, policy := types.UID(object.UID), metav1.DeletePropagationForeground
	options := metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}, PropagationPolicy: &policy}
	for _, api := range client.managedAPIs() {
		if api.kind != object.Kind {
			continue
		}
		err := api.remove(ctx, object.Namespace, object.Name, options)
		if err != nil && !apierrors.IsNotFound(err) && !apierrors.IsConflict(err) {
			return fmt.Errorf("%s の削除: %w", object.Kind, err)
		}
		return nil
	}
	return fmt.Errorf("知らない種類です: %s", object.Kind)
}

// DeleteOldVersion は、古い版の ConfigMap と Secret か、使えなくなった鍵の Secret を消す。
// 名前には持ち主の Deployment の UID が入るので、Deployment を読む。Deployment が無ければ、持ち主と一緒に消えているので何もしない。
func (client *Client) DeleteOldVersion(ctx context.Context, old model.OldVersion) error {
	namespace := old.Ref.Namespace()
	deployment, err := client.Clientset().AppsV1().Deployments(namespace).Get(ctx, old.Ref.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("Deployment の取得: %w", err)
	}
	if !old.Ref.ID.OwnedBy(deployment.Labels) {
		return fmt.Errorf("Deployment %s: %w", old.Ref.Name, ErrNotOwned)
	}
	name := configName(old.Workload(), deployment)
	if key := old.Key(); key != nil {
		return client.deleteSecret(ctx, namespace, apiKeySecretName(name, key))
	}
	return client.deleteConfigNamed(ctx, namespace, name)
}

// deleteConfigNamed は、同じ名前の ConfigMap と Secret を消す。無ければ何もしない。
func (client *Client) deleteConfigNamed(ctx context.Context, namespace, name string) error {
	err := client.Clientset().CoreV1().ConfigMaps(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("ConfigMap の削除: %w", err)
	}
	return client.deleteSecret(ctx, namespace, name)
}

// deleteSecret は、Secret を消す。無ければ何もしない。
func (client *Client) deleteSecret(ctx context.Context, namespace, name string) error {
	err := client.Clientset().CoreV1().Secrets(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("Secret の削除: %w", err)
	}
	return nil
}
