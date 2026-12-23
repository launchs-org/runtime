package kube

import (
	"context"
	"log/slog"
	"net/http"
	"sync"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/tools/cache"

	"github.com/launchs-org/shared/model"
)

// Resource は、手元に写しを持つ種類。ConfigMap と Secret は、読む権限を持たないので入れない(dev-docs/rbac.md)。
type Resource string

// 写しを持てる種類。
const (
	Namespaces      Resource = "namespaces"
	ResourceQuotas  Resource = "resourcequotas"
	NetworkPolicies Resource = "networkpolicies"
	Deployments     Resource = "deployments"
	Jobs            Resource = "jobs"
	Pods            Resource = "pods"
	Services        Resource = "services"
	Claims          Resource = "persistentvolumeclaims"
	Ingresses       Resource = "ingresses"
)

// objectCache は、watch で受け取った、実行基盤の印の付いたものの写し。
type objectCache struct {
	mutex      sync.RWMutex
	informers  map[Resource]cache.SharedIndexInformer
	podHandler PodHandler
	changed    chan struct{} // 写しのどれかが変わった合図。1つ溜まっていれば、それ以上は溜めない
}

// Changes は、写しのどれかが変わるたびに合図が届く通路を返す。続けて変われば、1つにまとまることがある。
func (client *Client) Changes() <-chan struct{} {
	return client.cache.changed
}

// notify は、変わったことを知らせる。受け取る側が前の合図をまだ見ていなければ、何もしない(watch を待たせないため)。
func (store *objectCache) notify() {
	select {
	case store.changed <- struct{}{}:
	default:
	}
}

// PodHandler は、Pod の変化を1つずつ受け取る相手。渡された Pod は写しと共有しているので、変えてはならない。
type PodHandler interface {
	// PodChanged は、Pod が増えたか変わったときに呼ばれる。増えたとき(写しを作り始めたときの、今ある Pod も)は before が nil。
	PodChanged(before, after *corev1.Pod)
	// PodGone は、Pod が消えたときに、最後に見た姿を渡す。
	PodGone(pod *corev1.Pod)
}

// HandlePods は、StartCache で Pods の写しを作る間、変化を handler にも渡すようにする。StartCache の前に呼ぶ。
func (client *Client) HandlePods(handler PodHandler) {
	client.cache.mutex.Lock()
	defer client.cache.mutex.Unlock()
	client.cache.podHandler = handler
}

// StartCache は、resources の写しを作り始める。ctx が終わると止まる。リーダーになるたびに呼び、前の写しは捨てる。
//
// 最初の一覧を読み終わるまで待たない。それまでは、model.CachedFirst の中でも API を読む。watch の権限が無いなどで
// 写しを作れなくても、仕事は止まらず、API を読む回数が増えるだけにするため。
func (client *Client) StartCache(ctx context.Context, resources ...Resource) {
	// 印の付いたものだけを受け取る。ほかの namespace の Pod などを、手元に溜めないため
	factory := informers.NewSharedInformerFactoryWithOptions(client.clientset, 0,
		informers.WithTweakListOptions(func(options *metav1.ListOptions) {
			options.LabelSelector = model.LabelManagedBy + "=" + model.ManagedByValue
		}),
		informers.WithTransform(withoutManagedFields))
	started := map[Resource]cache.SharedIndexInformer{}
	for _, resource := range resources {
		if informer := informerOf(factory, resource); informer != nil {
			started[resource] = informer
		}
	}
	client.cache.mutex.RLock()
	handler := client.cache.podHandler
	client.cache.mutex.RUnlock()
	if informer := started[Pods]; informer != nil && handler != nil {
		subscribe(ctx, Pods, informer, podEvents(handler))
	}
	for resource, informer := range started {
		subscribe(ctx, resource, informer, cache.ResourceEventHandlerFuncs{
			AddFunc:    func(any) { client.cache.notify() },
			UpdateFunc: func(any, any) { client.cache.notify() },
			DeleteFunc: func(any) { client.cache.notify() },
		})
	}
	factory.Start(ctx.Done())
	client.cache.mutex.Lock()
	defer client.cache.mutex.Unlock()
	client.cache.informers = started
}

// subscribe は、informer の通知を受け取り始める。受け取れなくても、間隔ごとの仕事は動くので、警告だけにする。
func subscribe(ctx context.Context, resource Resource, informer cache.SharedIndexInformer, handler cache.ResourceEventHandler) {
	if _, err := informer.AddEventHandler(handler); err != nil {
		slog.WarnContext(ctx, "変化の通知を受け取れません", "resource", string(resource), "error", err)
	}
}

// podEvents は、informer の通知を PodHandler の形にする。
func podEvents(handler PodHandler) cache.ResourceEventHandler {
	return cache.ResourceEventHandlerFuncs{
		AddFunc: func(item any) {
			if pod, ok := item.(*corev1.Pod); ok {
				handler.PodChanged(nil, pod)
			}
		},
		UpdateFunc: func(before, after any) {
			old, oldOK := before.(*corev1.Pod)
			pod, ok := after.(*corev1.Pod)
			if oldOK && ok {
				handler.PodChanged(old, pod)
			}
		},
		DeleteFunc: func(item any) {
			// watch が切れている間に消えたものは、最後に見た姿がこの型に包まれて届く
			if missed, ok := item.(cache.DeletedFinalStateUnknown); ok {
				item = missed.Obj
			}
			if pod, ok := item.(*corev1.Pod); ok {
				handler.PodGone(pod)
			}
		},
	}
}

// withoutManagedFields は、使わない管理用の情報(どの項目を誰が書いたか)を捨てる。大きいので、写しのメモリを減らすため。
func withoutManagedFields(item any) (any, error) {
	if object, err := meta.Accessor(item); err == nil {
		object.SetManagedFields(nil)
	}
	return item, nil
}

// informerOf は、種類ごとの informer を返す。知らない種類なら nil。
func informerOf(factory informers.SharedInformerFactory, resource Resource) cache.SharedIndexInformer {
	switch resource {
	case Namespaces:
		return factory.Core().V1().Namespaces().Informer()
	case ResourceQuotas:
		return factory.Core().V1().ResourceQuotas().Informer()
	case NetworkPolicies:
		return factory.Networking().V1().NetworkPolicies().Informer()
	case Deployments:
		return factory.Apps().V1().Deployments().Informer()
	case Jobs:
		return factory.Batch().V1().Jobs().Informer()
	case Pods:
		return factory.Core().V1().Pods().Informer()
	case Services:
		return factory.Core().V1().Services().Informer()
	case Claims:
		return factory.Core().V1().PersistentVolumeClaims().Informer()
	case Ingresses:
		return factory.Networking().V1().Ingresses().Informer()
	default:
		return nil
	}
}

// ready は、写しを読んでよいとき(ctx に印があり、最初の一覧を読み終わっている)だけ、その種類の写しを返す。
func (store *objectCache) ready(ctx context.Context, resource Resource) cache.Indexer {
	if !model.ReadsCache(ctx) {
		return nil
	}
	store.mutex.RLock()
	defer store.mutex.RUnlock()
	informer := store.informers[resource]
	if informer == nil || !informer.HasSynced() {
		return nil
	}
	return informer.GetIndexer()
}

// copier は、写しの中のもの。渡した先で変えられても写しが壊れないよう、複製して返す。
type copier[Object any] interface{ DeepCopy() Object }

// cachedGet は、写しにあればその複製を、無ければ live(API の読み込み)の結果を返す。
// 写しに無いことを「無い」とはみなさない。印の無い同じ名前のものや、写しの遅れと区別できないため。
func cachedGet[Object copier[Object]](ctx context.Context, store *objectCache, resource Resource, key cache.ObjectName, live func() (Object, error)) (Object, error) {
	if indexer := store.ready(ctx, resource); indexer != nil {
		if item, found, err := indexer.GetByKey(key.String()); err == nil && found {
			if object, ok := item.(Object); ok {
				return object.DeepCopy(), nil
			}
		}
	}
	return live()
}

// listScope は、一覧を読む種類と namespace。
type listScope struct {
	resource  Resource
	namespace string
}

// cachedList は、写しの中の、条件に合うものの複製を返す。写しで答えられなければ false。
// fieldsOf は、FieldSelector で比べる項目を返す。使えない項目が条件にあれば、API に任せる。
func cachedList[Object interface {
	copier[Object]
	metav1.Object
}](ctx context.Context, store *objectCache, scope listScope, options metav1.ListOptions, fieldsOf func(Object) fields.Set) ([]Object, bool) {
	indexer := store.ready(ctx, scope.resource)
	if indexer == nil || scope.namespace == "" || options.Continue != "" {
		return nil, false
	}
	selector, labelErr := labels.Parse(options.LabelSelector)
	fieldSelector, fieldErr := fields.ParseSelector(options.FieldSelector)
	items, indexErr := indexer.ByIndex(cache.NamespaceIndex, scope.namespace)
	if labelErr != nil || fieldErr != nil || indexErr != nil {
		return nil, false
	}
	var found []Object
	for _, item := range items {
		object, ok := item.(Object)
		if !ok {
			return nil, false
		}
		known := fieldsOf(object)
		for _, requirement := range fieldSelector.Requirements() {
			if !known.Has(requirement.Field) {
				return nil, false
			}
		}
		if options.Limit > 0 && int64(len(found)) == options.Limit {
			break
		}
		if selector.Matches(labels.Set(object.GetLabels())) && fieldSelector.Matches(known) {
			found = append(found, object.DeepCopy())
		}
	}
	return found, true
}

// readOnlyTransport は、写しを読んだ判断のまま Kubernetes に書くのを、通信の直前で止める(model.ErrNeedLive)。
// 書く呼び出しは種類も場所も多く、1つずつ確かめると漏れるので、すべてが通る所に置く。
type readOnlyTransport struct {
	next http.RoundTripper
}

// RoundTrip は、写しを読んでよい context の、読む以外の呼び出しを断る。
func (transport readOnlyTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.Method != http.MethodGet {
		if err := model.RequireLive(request.Context()); err != nil {
			return nil, err
		}
	}
	return transport.next.RoundTrip(request)
}
