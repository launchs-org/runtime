package cluster

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// annotationTraefikPriority は、Traefik の規則の優先順位。Traefik だけが読み、ほかの Ingress コントローラーは無視する。
const annotationTraefikPriority = "traefik.ingress.kubernetes.io/router.priority"

var (
	// ErrIngressNotOwned は、同じ名前の Ingress があるが、この Route のものではないことを表す。
	ErrIngressNotOwned = errors.New("この Route の Ingress ではありません")
	// ErrIngressTerminating は、Ingress を消している途中で、まだ作り直せないことを表す。
	ErrIngressTerminating = errors.New("Ingress を消している途中です")
)

// RouteClient は、Route を Ingress にする操作。
type RouteClient struct {
	client *Client
	class  string // Ingress の種類(IngressClass の名前)。空ならクラスタの既定
}

// NewRouteClient は RouteClient を作る。
func NewRouteClient(client *Client, class string) *RouteClient {
	return &RouteClient{client: client, class: class}
}

// ingressManifest は、Route の Ingress を組み立てる。名前は Route の ID から作る。exposed は、今の Service が受けている番号。
func (routes *RouteClient) ingressManifest(route model.Route, exposed []int) (*networkingv1.Ingress, error) {
	port, err := route.ServicePort(exposed)
	if err != nil {
		return nil, err
	}
	backend := networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
		Name: route.WorkloadName, Port: networkingv1.ServiceBackendPort{Number: int32(port)},
	}}
	ingress := &networkingv1.Ingress{
		TypeMeta: metav1.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: "Ingress"},
		ObjectMeta: metav1.ObjectMeta{
			Name: route.ID.ObjectName(), Namespace: route.Namespace(),
			Labels: map[string]string{
				sharedmodel.LabelManagedBy: sharedmodel.ManagedByValue,
				sharedmodel.LabelTenantID:  route.TenantID.String(),
				sharedmodel.LabelRouteID:   route.ID.String(),
			},
			Annotations: map[string]string{
				sharedmodel.AnnotationRouteGeneration: strconv.FormatInt(route.Generation, 10),
				annotationTraefikPriority:             strconv.Itoa(route.Priority()),
			},
		},
		Spec: networkingv1.IngressSpec{Rules: []networkingv1.IngressRule{{
			Host:             route.Host,
			IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{Paths: ingressPaths(route.Path, backend)}},
		}}},
	}
	// 空なら付けない(付けないと、クラスタの既定の種類になる)
	if routes.class != "" {
		ingress.Spec.IngressClassName = &routes.class
	}
	return ingress, nil
}

// ingressPaths は、path の前方一致を、`/` で区切った部分ごとに比べる形で返す。
// Traefik の Prefix は文字列の前方一致で、`/api` が `/apix` にも当たるので、`/api` ちょうどと `/api/` の前方一致の2つに分ける。
func ingressPaths(path string, backend networkingv1.IngressBackend) []networkingv1.HTTPIngressPath {
	exact, prefix := networkingv1.PathTypeExact, networkingv1.PathTypePrefix
	if path == "/" {
		return []networkingv1.HTTPIngressPath{{Path: path, PathType: &prefix, Backend: backend}}
	}
	return []networkingv1.HTTPIngressPath{
		{Path: path, PathType: &exact, Backend: backend},
		{Path: path + "/", PathType: &prefix, Backend: backend},
	}
}

// ApplyRoute は、Ingress を作るか、違いがあれば置き換える。作る直前に stillWanted で行がまだあるかを確かめる
// (一覧を読んだ後で消された Route の入口を開けないため)。
func (routes *RouteClient) ApplyRoute(ctx context.Context, route model.Route, stillWanted model.CreateGuard) error {
	exposed, err := routes.exposedPorts(ctx, route)
	if err != nil {
		return err
	}
	desired, err := routes.ingressManifest(route, exposed)
	if err != nil {
		return err
	}
	api := routes.client.Clientset().NetworkingV1().Ingresses(route.Namespace())
	existing, err := api.Get(ctx, desired.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return routes.createIngress(ctx, route, desired, stillWanted)
	}
	if err != nil {
		return fmt.Errorf("Ingress の取得: %w", err)
	}
	if !route.ID.OwnedBy(existing.Labels) {
		return fmt.Errorf("Ingress %s: %w", desired.Name, ErrIngressNotOwned)
	}
	if existing.DeletionTimestamp != nil {
		return fmt.Errorf("Ingress %s: %w", desired.Name, ErrIngressTerminating)
	}
	updated, changed := mergeIngress(existing, desired)
	if !changed {
		return nil
	}
	// 読んだときの resourceVersion が付いているので、間に変えられていたら Conflict になり、次の回にやり直す
	if _, err := api.Update(ctx, updated, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("Ingress の置き換え: %w", err)
	}
	slog.InfoContext(ctx, "Ingress を置き換えました", "route_id", route.ID.String(), "tenant_id", route.TenantID.String())
	return nil
}

// createIngress は、行がまだあることを確かめて Ingress を作り、作った後でもう一度確かめる。
// 作る間に削除が受け付けられ、watcher が「Ingress が無い」と見て行を消していると、残った入口を消す行が無いので、ここで消す。
func (routes *RouteClient) createIngress(ctx context.Context, route model.Route, desired *networkingv1.Ingress, stillWanted model.CreateGuard) error {
	wanted, err := stillWanted(ctx)
	if err != nil {
		return fmt.Errorf("作る前の確認: %w", err)
	}
	if !wanted {
		return nil
	}
	if _, err := routes.client.Clientset().NetworkingV1().Ingresses(route.Namespace()).Create(ctx, desired, metav1.CreateOptions{}); err != nil {
		return fmt.Errorf("Ingress の作成: %w", err)
	}
	slog.InfoContext(ctx, "Ingress を作りました", "route_id", route.ID.String(), "tenant_id", route.TenantID.String())
	wanted, err = stillWanted(ctx)
	if err != nil {
		return fmt.Errorf("作った後の確認: %w", err)
	}
	if !wanted {
		return routes.DeleteRoute(ctx, route)
	}
	return nil
}

// exposedPorts は、向け先の Service が今受けている TCP の番号を返す。版の切り替えの途中でなければ、要らないので読まない。
func (routes *RouteClient) exposedPorts(ctx context.Context, route model.Route) ([]int, error) {
	if len(route.OlderPorts) == 0 {
		return nil, nil
	}
	service, err := routes.client.Clientset().CoreV1().Services(route.Namespace()).Get(ctx, route.WorkloadName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("Service の取得: %w", err)
	}
	var exposed []int
	for _, port := range service.Spec.Ports {
		if port.Protocol != corev1.ProtocolUDP {
			exposed = append(exposed, int(port.Port))
		}
	}
	return exposed, nil
}

// routedTo は、name の Workload の Service を指している、実行基盤の Ingress が残っているかを返す。
func (client *Client) routedTo(ctx context.Context, namespace, name string) (bool, error) {
	selector := sharedmodel.LabelManagedBy + "=" + sharedmodel.ManagedByValue
	ingresses, err := client.Clientset().NetworkingV1().Ingresses(namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return false, fmt.Errorf("Ingress の一覧の取得: %w", err)
	}
	for _, ingress := range ingresses.Items {
		for _, rule := range ingress.Spec.Rules {
			if rule.HTTP != nil && slices.ContainsFunc(rule.HTTP.Paths, func(path networkingv1.HTTPIngressPath) bool {
				return path.Backend.Service != nil && path.Backend.Service.Name == name
			}) {
				return true, nil
			}
		}
	}
	return false, nil
}

// mergeIngress は、今の Ingress の spec と、こちらが付けるラベルと注釈を、あるべき姿にしたものと、違いがあったかを返す。
// spec は全体を比べる(足された host や TLS も戻す)。ほかのものが付けたラベルと注釈は残す。
func mergeIngress(existing, desired *networkingv1.Ingress) (*networkingv1.Ingress, bool) {
	merged := existing.DeepCopy()
	merged.Spec = *desired.Spec.DeepCopy()
	// 種類を指定しないときは、Kubernetes が作成のときに既定の種類を書き足す。毎回違うと見なさないよう、今のものを使う
	if desired.Spec.IngressClassName == nil {
		merged.Spec.IngressClassName = existing.Spec.IngressClassName
	}
	merged.Labels = withEntries(existing.Labels, desired.Labels)
	merged.Annotations = withEntries(existing.Annotations, desired.Annotations)
	return merged, !equality.Semantic.DeepEqual(existing, merged)
}

// withEntries は、current の写しに entries を上書きしたものを返す。
func withEntries(current, entries map[string]string) map[string]string {
	result := make(map[string]string, len(current)+len(entries))
	maps.Copy(result, current)
	maps.Copy(result, entries)
	return result
}

// DeleteRoute は Ingress を消す。無ければ何もしない。この Route のものでなければ触らない。
func (routes *RouteClient) DeleteRoute(ctx context.Context, route model.Route) error {
	api, name := routes.client.Clientset().NetworkingV1().Ingresses(route.Namespace()), route.ID.ObjectName()
	existing, err := api.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("Ingress の取得: %w", err)
	}
	if !route.ID.OwnedBy(existing.Labels) {
		return fmt.Errorf("Ingress %s: %w", name, ErrIngressNotOwned)
	}
	if existing.DeletionTimestamp != nil {
		return nil
	}
	options := metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &existing.UID}}
	if err := api.Delete(ctx, name, options); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("Ingress の削除: %w", err)
	}
	slog.InfoContext(ctx, "Ingress の削除を指示しました", "route_id", route.ID.String(), "tenant_id", route.TenantID.String())
	return nil
}
