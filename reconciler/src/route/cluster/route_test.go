package cluster

import (
	"context"
	"errors"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/launchs-org/reconciler/base/fixture"
	"github.com/launchs-org/shared/kube"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/route/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// testRoute は、テストの Route。
func testRoute() model.Route {
	return model.Route{
		ID: "0190a1b2-0000-7000-8000-0000000000dd", TenantID: fixture.TenantID, Host: "a.example.com", Path: "/api", Port: "web", Generation: 2,
		WorkloadName: "api", CurrentPorts: []sharedmodel.PortRecord{{Name: "web", Port: 8080, Protocol: "http"}},
	}
}

// ingressOf は、偽物の Ingress を読む。
func ingressOf(test *testing.T, client *kube.Client) *networkingv1.Ingress {
	test.Helper()
	ingress, err := client.Clientset().NetworkingV1().Ingresses(testRoute().Namespace()).Get(test.Context(), testRoute().ID.ObjectName(), metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	return ingress
}

// TestRouteClient_Manifest は、Ingress の形を確かめる。`/` の Route は、前方一致の1つだけになる。
func TestRouteClient_Manifest(test *testing.T) {
	manifest, err := NewRouteClient(nil, "traefik").ingressManifest(testRoute(), nil)
	if err != nil {
		test.Fatal(err)
	}
	fixture.AssertGolden(test, "ingress", manifest)
	root := testRoute()
	root.Path = "/"
	manifest, err = NewRouteClient(nil, "").ingressManifest(root, nil)
	if err != nil || manifest.Spec.IngressClassName != nil {
		test.Fatalf("種類を付けないはずが %+v、%v でした", manifest, err)
	}
	if paths := manifest.Spec.Rules[0].HTTP.Paths; len(paths) != 1 || paths[0].Path != "/" || *paths[0].PathType != networkingv1.PathTypePrefix {
		test.Errorf("/ の前方一致だけのはずが %+v でした", paths)
	}
}

// TestRouteClient_ApplyRoute は、同じなら書かず、付け替えと手での変更を直し、Kubernetes が足した種類とほかの注釈を残すことを確かめる。
func TestRouteClient_ApplyRoute(test *testing.T) {
	client, clientset := newTestClient()
	routes := NewRouteClient(client, "")
	apply := func(route model.Route) {
		test.Helper()
		if err := routes.ApplyRoute(test.Context(), route, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
	}
	apply(testRoute())
	// Kubernetes が既定の種類を書き足し、ほかのものが注釈を付けた形にする
	class := "traefik"
	defaulted := ingressOf(test, client)
	defaulted.Spec.IngressClassName = &class
	defaulted.Annotations["example.com/other"] = "x"
	ingresses := client.Clientset().NetworkingV1().Ingresses(defaulted.Namespace)
	if _, err := ingresses.Update(test.Context(), defaulted, metav1.UpdateOptions{}); err != nil {
		test.Fatal(err)
	}
	clientset.ClearActions()
	apply(testRoute())
	if actions := fixture.ActionNames(clientset); len(actions) != 0 {
		test.Fatalf("何も書かないはずが %v でした", actions)
	}

	moved := testRoute()
	moved.WorkloadName, moved.Generation = "next", 3
	apply(moved)
	got := ingressOf(test, client)
	if got.Spec.Rules[0].HTTP.Paths[1].Backend.Service.Name != "next" || got.Annotations[sharedmodel.AnnotationRouteGeneration] != "3" ||
		got.Annotations["example.com/other"] != "x" || got.Spec.IngressClassName == nil {
		test.Errorf("向け先と世代だけが変わるはずが %+v でした", got)
	}
	// 手で足された host を戻す
	got.Spec.Rules = append(got.Spec.Rules, networkingv1.IngressRule{Host: "evil.example.com"})
	if _, err := ingresses.Update(test.Context(), got, metav1.UpdateOptions{}); err != nil {
		test.Fatal(err)
	}
	apply(moved)
	if rules := ingressOf(test, client).Spec.Rules; len(rules) != 1 {
		test.Errorf("足された host を戻すはずが %+v でした", rules)
	}
}

// TestRouteClient_Guards は、消された Route の入口を開けないこと、持ち主の違うものに触らないこと、削除を確かめる。
func TestRouteClient_Guards(test *testing.T) {
	client, clientset := newTestClient()
	routes := NewRouteClient(client, "")
	missing := testRoute()
	missing.Port = "gone"
	if err := routes.ApplyRoute(test.Context(), missing, fixture.AlwaysWanted); !errors.Is(err, model.ErrRoutePortMissing) {
		test.Errorf("ポートが無ければ失敗のはずが %v でした", err)
	}
	if err := routes.ApplyRoute(test.Context(), testRoute(), fixture.Guard(false, nil)); err != nil || len(fixture.ActionNames(clientset)) != 0 {
		test.Errorf("作らないはずが %v、%v でした", fixture.ActionNames(clientset), err)
	}
	broken := errors.New("DB に届きません")
	if err := routes.ApplyRoute(test.Context(), testRoute(), fixture.Guard(true, broken)); !errors.Is(err, broken) {
		test.Errorf("確かめられなければ失敗のはずが %v でした", err)
	}
	if err := routes.DeleteRoute(test.Context(), testRoute()); err != nil {
		test.Errorf("無ければ何もしないはずが %v でした", err)
	}
	if err := routes.ApplyRoute(test.Context(), testRoute(), fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	if err := routes.DeleteRoute(test.Context(), testRoute()); err != nil {
		test.Fatal(err)
	}

	foreign := &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: testRoute().ID.ObjectName(), Namespace: testRoute().Namespace()}}
	client, _ = newTestClient(foreign)
	routes = NewRouteClient(client, "")
	for name, err := range map[string]error{
		"反映": routes.ApplyRoute(test.Context(), testRoute(), fixture.AlwaysWanted), "削除": routes.DeleteRoute(test.Context(), testRoute()),
	} {
		if !errors.Is(err, ErrIngressNotOwned) {
			test.Errorf("%s: 別の Ingress には触らないはずが %v でした", name, err)
		}
	}
	now := metav1.Now()
	manifest, err := routes.ingressManifest(testRoute(), nil)
	if err != nil {
		test.Fatal(err)
	}
	manifest.DeletionTimestamp, manifest.Finalizers = &now, []string{"example.com/wait"}
	client, clientset = newTestClient(manifest)
	routes = NewRouteClient(client, "")
	if err := routes.ApplyRoute(test.Context(), testRoute(), fixture.AlwaysWanted); !errors.Is(err, ErrIngressTerminating) {
		test.Errorf("消している途中は作り直せないはずが %v でした", err)
	}
	if err := routes.DeleteRoute(test.Context(), testRoute()); err != nil || len(fixture.ActionNames(clientset)) != 0 {
		test.Errorf("もう一度消さないはずが %v、%v でした", fixture.ActionNames(clientset), err)
	}
}

// TestRouteClient_CreateRace は、作る間に削除が受け付けられていたら、作った入口を残さないことを確かめる。
func TestRouteClient_CreateRace(test *testing.T) {
	client, clientset := newTestClient()
	calls := 0
	deletedMeanwhile := func(context.Context) (bool, error) {
		calls++
		return calls == 1, nil
	}
	if err := NewRouteClient(client, "").ApplyRoute(test.Context(), testRoute(), deletedMeanwhile); err != nil {
		test.Fatal(err)
	}
	if actions := fixture.ActionNames(clientset); len(actions) != 2 || !strings.HasPrefix(actions[1], "delete") {
		test.Errorf("作った後で消すはずが %v でした", actions)
	}
}

// TestRouteClient_ExposedPort は、版の切り替えの途中に、Service に残っている前の版の番号へ向けることを確かめる。
func TestRouteClient_ExposedPort(test *testing.T) {
	service := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: testRoute().Namespace()}, Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{
		{Port: 8080, Protocol: corev1.ProtocolTCP}, {Port: 9090, Protocol: corev1.ProtocolTCP}, {Port: 7070, Protocol: corev1.ProtocolUDP},
	}}}
	client, _ := newTestClient(service)
	route := testRoute()
	for _, number := range []int{7070, 9090} {
		route.OlderPorts = append(route.OlderPorts, []sharedmodel.PortRecord{{Name: "web", Port: number, Protocol: "http"}})
	}
	if err := NewRouteClient(client, "").ApplyRoute(test.Context(), route, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	if got := ingressOf(test, client).Spec.Rules[0].HTTP.Paths[0].Backend.Service.Port.Number; got != 9090 {
		test.Errorf("TCP で受けている 9090 のはずが %d でした", got)
	}
}

// newTestClient は、client-go の偽物につないだクライアントと、その偽物を返す。
func newTestClient(objects ...runtime.Object) (*kube.Client, *fake.Clientset) {
	clientset := fake.NewClientset(objects...)
	return kube.NewClientFromClientset(clientset, "https://test"), clientset
}
