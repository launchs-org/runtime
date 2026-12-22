package kube

import (
	"context"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/client-go/kubernetes"
	typedappsv1 "k8s.io/client-go/kubernetes/typed/apps/v1"
	typedbatchv1 "k8s.io/client-go/kubernetes/typed/batch/v1"
	typedcorev1 "k8s.io/client-go/kubernetes/typed/core/v1"
	typednetworkingv1 "k8s.io/client-go/kubernetes/typed/networking/v1"
	"k8s.io/client-go/tools/cache"
)

// cachedClientset は、読む呼び出しの一部を、写しから答える clientset。
// model.CachedFirst の中で、写しができているときだけ写しを読み、それ以外は、元の clientset をそのまま使う。
// 呼ぶ側のコードを、写しを読むときと API を読むときで分けないために、clientset の形にしている。
type cachedClientset struct {
	kubernetes.Interface
	store *objectCache
}

// coreAPI は、CoreV1 の読み込みを写しから答える。
type coreAPI struct {
	typedcorev1.CoreV1Interface
	store *objectCache
}

// CoreV1 は、写しから答える CoreV1 を返す。
func (clientset cachedClientset) CoreV1() typedcorev1.CoreV1Interface {
	return coreAPI{CoreV1Interface: clientset.Interface.CoreV1(), store: clientset.store}
}

// appsAPI は、AppsV1 の読み込みを写しから答える。
type appsAPI struct {
	typedappsv1.AppsV1Interface
	store *objectCache
}

// AppsV1 は、写しから答える AppsV1 を返す。
func (clientset cachedClientset) AppsV1() typedappsv1.AppsV1Interface {
	return appsAPI{AppsV1Interface: clientset.Interface.AppsV1(), store: clientset.store}
}

// batchAPI は、BatchV1 の読み込みを写しから答える。
type batchAPI struct {
	typedbatchv1.BatchV1Interface
	store *objectCache
}

// BatchV1 は、写しから答える BatchV1 を返す。
func (clientset cachedClientset) BatchV1() typedbatchv1.BatchV1Interface {
	return batchAPI{BatchV1Interface: clientset.Interface.BatchV1(), store: clientset.store}
}

// networkingAPI は、NetworkingV1 の読み込みを写しから答える。
type networkingAPI struct {
	typednetworkingv1.NetworkingV1Interface
	store *objectCache
}

// NetworkingV1 は、写しから答える NetworkingV1 を返す。
func (clientset cachedClientset) NetworkingV1() typednetworkingv1.NetworkingV1Interface {
	return networkingAPI{NetworkingV1Interface: clientset.Interface.NetworkingV1(), store: clientset.store}
}

// cachedNamespaces は、Namespace の読み込みを写しから答える。
type cachedNamespaces struct {
	typedcorev1.NamespaceInterface
	store *objectCache
}

// Namespaces は、写しから答える Namespaces を返す。
func (api coreAPI) Namespaces() typedcorev1.NamespaceInterface {
	return cachedNamespaces{NamespaceInterface: api.CoreV1Interface.Namespaces(), store: api.store}
}

// Get は、Namespace を1つ読む。
func (api cachedNamespaces) Get(ctx context.Context, name string, options metav1.GetOptions) (*corev1.Namespace, error) {
	return cachedGet(ctx, api.store, Namespaces, cache.ObjectName{Name: name}, func() (*corev1.Namespace, error) {
		return api.NamespaceInterface.Get(ctx, name, options)
	})
}

// cachedResourceQuotas は、ResourceQuota の読み込みを写しから答える。
type cachedResourceQuotas struct {
	typedcorev1.ResourceQuotaInterface
	store     *objectCache
	namespace string
}

// ResourceQuotas は、写しから答える ResourceQuotas を返す。
func (api coreAPI) ResourceQuotas(namespace string) typedcorev1.ResourceQuotaInterface {
	return cachedResourceQuotas{ResourceQuotaInterface: api.CoreV1Interface.ResourceQuotas(namespace), store: api.store, namespace: namespace}
}

// Get は、ResourceQuota を1つ読む。
func (api cachedResourceQuotas) Get(ctx context.Context, name string, options metav1.GetOptions) (*corev1.ResourceQuota, error) {
	return cachedGet(ctx, api.store, ResourceQuotas, cache.ObjectName{Namespace: api.namespace, Name: name}, func() (*corev1.ResourceQuota, error) {
		return api.ResourceQuotaInterface.Get(ctx, name, options)
	})
}

// cachedServices は、Service の読み込みを写しから答える。
type cachedServices struct {
	typedcorev1.ServiceInterface
	store     *objectCache
	namespace string
}

// Services は、写しから答える Services を返す。
func (api coreAPI) Services(namespace string) typedcorev1.ServiceInterface {
	return cachedServices{ServiceInterface: api.CoreV1Interface.Services(namespace), store: api.store, namespace: namespace}
}

// Get は、Service を1つ読む。
func (api cachedServices) Get(ctx context.Context, name string, options metav1.GetOptions) (*corev1.Service, error) {
	return cachedGet(ctx, api.store, Services, cache.ObjectName{Namespace: api.namespace, Name: name}, func() (*corev1.Service, error) {
		return api.ServiceInterface.Get(ctx, name, options)
	})
}

// cachedPersistentVolumeClaims は、PersistentVolumeClaim の読み込みを写しから答える。
type cachedPersistentVolumeClaims struct {
	typedcorev1.PersistentVolumeClaimInterface
	store     *objectCache
	namespace string
}

// PersistentVolumeClaims は、写しから答える PersistentVolumeClaims を返す。
func (api coreAPI) PersistentVolumeClaims(namespace string) typedcorev1.PersistentVolumeClaimInterface {
	return cachedPersistentVolumeClaims{PersistentVolumeClaimInterface: api.CoreV1Interface.PersistentVolumeClaims(namespace), store: api.store, namespace: namespace}
}

// Get は、PersistentVolumeClaim を1つ読む。
func (api cachedPersistentVolumeClaims) Get(ctx context.Context, name string, options metav1.GetOptions) (*corev1.PersistentVolumeClaim, error) {
	return cachedGet(ctx, api.store, Claims, cache.ObjectName{Namespace: api.namespace, Name: name}, func() (*corev1.PersistentVolumeClaim, error) {
		return api.PersistentVolumeClaimInterface.Get(ctx, name, options)
	})
}

// cachedPods は、Pod の読み込みを写しから答える。
type cachedPods struct {
	typedcorev1.PodInterface
	store     *objectCache
	namespace string
}

// Pods は、写しから答える Pods を返す。
func (api coreAPI) Pods(namespace string) typedcorev1.PodInterface {
	return cachedPods{PodInterface: api.CoreV1Interface.Pods(namespace), store: api.store, namespace: namespace}
}

// Get は、Pod を1つ読む。
func (api cachedPods) Get(ctx context.Context, name string, options metav1.GetOptions) (*corev1.Pod, error) {
	return cachedGet(ctx, api.store, Pods, cache.ObjectName{Namespace: api.namespace, Name: name}, func() (*corev1.Pod, error) {
		return api.PodInterface.Get(ctx, name, options)
	})
}

// cachedDeployments は、Deployment の読み込みを写しから答える。
type cachedDeployments struct {
	typedappsv1.DeploymentInterface
	store     *objectCache
	namespace string
}

// Deployments は、写しから答える Deployments を返す。
func (api appsAPI) Deployments(namespace string) typedappsv1.DeploymentInterface {
	return cachedDeployments{DeploymentInterface: api.AppsV1Interface.Deployments(namespace), store: api.store, namespace: namespace}
}

// Get は、Deployment を1つ読む。
func (api cachedDeployments) Get(ctx context.Context, name string, options metav1.GetOptions) (*appsv1.Deployment, error) {
	return cachedGet(ctx, api.store, Deployments, cache.ObjectName{Namespace: api.namespace, Name: name}, func() (*appsv1.Deployment, error) {
		return api.DeploymentInterface.Get(ctx, name, options)
	})
}

// cachedJobs は、Job の読み込みを写しから答える。
type cachedJobs struct {
	typedbatchv1.JobInterface
	store     *objectCache
	namespace string
}

// Jobs は、写しから答える Jobs を返す。
func (api batchAPI) Jobs(namespace string) typedbatchv1.JobInterface {
	return cachedJobs{JobInterface: api.BatchV1Interface.Jobs(namespace), store: api.store, namespace: namespace}
}

// Get は、Job を1つ読む。
func (api cachedJobs) Get(ctx context.Context, name string, options metav1.GetOptions) (*batchv1.Job, error) {
	return cachedGet(ctx, api.store, Jobs, cache.ObjectName{Namespace: api.namespace, Name: name}, func() (*batchv1.Job, error) {
		return api.JobInterface.Get(ctx, name, options)
	})
}

// cachedNetworkPolicies は、NetworkPolicy の読み込みを写しから答える。
type cachedNetworkPolicies struct {
	typednetworkingv1.NetworkPolicyInterface
	store     *objectCache
	namespace string
}

// NetworkPolicies は、写しから答える NetworkPolicies を返す。
func (api networkingAPI) NetworkPolicies(namespace string) typednetworkingv1.NetworkPolicyInterface {
	return cachedNetworkPolicies{NetworkPolicyInterface: api.NetworkingV1Interface.NetworkPolicies(namespace), store: api.store, namespace: namespace}
}

// Get は、NetworkPolicy を1つ読む。
func (api cachedNetworkPolicies) Get(ctx context.Context, name string, options metav1.GetOptions) (*networkingv1.NetworkPolicy, error) {
	return cachedGet(ctx, api.store, NetworkPolicies, cache.ObjectName{Namespace: api.namespace, Name: name}, func() (*networkingv1.NetworkPolicy, error) {
		return api.NetworkPolicyInterface.Get(ctx, name, options)
	})
}

// cachedIngresses は、Ingress の読み込みを写しから答える。
type cachedIngresses struct {
	typednetworkingv1.IngressInterface
	store     *objectCache
	namespace string
}

// Ingresses は、写しから答える Ingresses を返す。
func (api networkingAPI) Ingresses(namespace string) typednetworkingv1.IngressInterface {
	return cachedIngresses{IngressInterface: api.NetworkingV1Interface.Ingresses(namespace), store: api.store, namespace: namespace}
}

// Get は、Ingress を1つ読む。
func (api cachedIngresses) Get(ctx context.Context, name string, options metav1.GetOptions) (*networkingv1.Ingress, error) {
	return cachedGet(ctx, api.store, Ingresses, cache.ObjectName{Namespace: api.namespace, Name: name}, func() (*networkingv1.Ingress, error) {
		return api.IngressInterface.Get(ctx, name, options)
	})
}

// List は、Pod の一覧を読む。
func (api cachedPods) List(ctx context.Context, options metav1.ListOptions) (*corev1.PodList, error) {
	found, ok := cachedList(ctx, api.store, listScope{resource: Pods, namespace: api.namespace}, options, func(pod *corev1.Pod) fields.Set {
		return fields.Set{"status.phase": string(pod.Status.Phase)}
	})
	if !ok {
		return api.PodInterface.List(ctx, options)
	}
	list := &corev1.PodList{}
	for _, item := range found {
		list.Items = append(list.Items, *item)
	}
	return list, nil
}

// List は、Ingress の一覧を読む。
func (api cachedIngresses) List(ctx context.Context, options metav1.ListOptions) (*networkingv1.IngressList, error) {
	found, ok := cachedList(ctx, api.store, listScope{resource: Ingresses, namespace: api.namespace}, options, func(_ *networkingv1.Ingress) fields.Set {
		return fields.Set{}
	})
	if !ok {
		return api.IngressInterface.List(ctx, options)
	}
	list := &networkingv1.IngressList{}
	for _, item := range found {
		list.Items = append(list.Items, *item)
	}
	return list, nil
}
