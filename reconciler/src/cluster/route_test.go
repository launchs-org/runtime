package cluster

import (
	"errors"
	"testing"

	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// testRoute は、テストの Route。
func testRoute() model.Route {
	return model.Route{
		ID: "0190a1b2-0000-7000-8000-0000000000dd", TenantID: testTenant().ID, Host: "a.example.com", Path: "/api", Port: "web", Generation: 2,
		WorkloadName: "api", CurrentPorts: []sharedmodel.PortRecord{{Name: "web", Port: 8080, Protocol: "http"}},
	}
}

// ingressOf は、偽物の Ingress を読む。
func ingressOf(test *testing.T, client *Client) *networkingv1.Ingress {
	test.Helper()
	ingress, err := client.Clientset().NetworkingV1().Ingresses(testRoute().Namespace()).Get(test.Context(), testRoute().ID.ObjectName(), metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	return ingress
}

// TestRouteClient_Manifest は、Ingress の形を確かめる。`/` の Route は、前方一致の1つだけになる。
func TestRouteClient_Manifest(test *testing.T) {
	manifest, err := NewRouteClient(nil, "traefik").ingressManifest(testRoute())
	if err != nil {
		test.Fatal(err)
	}
	assertGolden(test, "ingress", manifest)
	root := testRoute()
	root.Path = "/"
	manifest, err = NewRouteClient(nil, "").ingressManifest(root)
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
		if err := routes.ApplyRoute(test.Context(), route, alwaysWanted); err != nil {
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
	if actions := actionNames(clientset); len(actions) != 0 {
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
	if err := routes.ApplyRoute(test.Context(), missing, alwaysWanted); !errors.Is(err, model.ErrRoutePortMissing) {
		test.Errorf("ポートが無ければ失敗のはずが %v でした", err)
	}
	if err := routes.ApplyRoute(test.Context(), testRoute(), guard(false, nil)); err != nil || len(actionNames(clientset)) != 0 {
		test.Errorf("作らないはずが %v、%v でした", actionNames(clientset), err)
	}
	broken := errors.New("DB に届きません")
	if err := routes.ApplyRoute(test.Context(), testRoute(), guard(true, broken)); !errors.Is(err, broken) {
		test.Errorf("確かめられなければ失敗のはずが %v でした", err)
	}
	if err := routes.DeleteRoute(test.Context(), testRoute()); err != nil {
		test.Errorf("無ければ何もしないはずが %v でした", err)
	}
	if err := routes.ApplyRoute(test.Context(), testRoute(), alwaysWanted); err != nil {
		test.Fatal(err)
	}
	if err := routes.DeleteRoute(test.Context(), testRoute()); err != nil {
		test.Fatal(err)
	}

	foreign := &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: testRoute().ID.ObjectName(), Namespace: testRoute().Namespace()}}
	client, _ = newTestClient(foreign)
	routes = NewRouteClient(client, "")
	for name, err := range map[string]error{
		"反映": routes.ApplyRoute(test.Context(), testRoute(), alwaysWanted), "削除": routes.DeleteRoute(test.Context(), testRoute()),
	} {
		if !errors.Is(err, ErrIngressNotOwned) {
			test.Errorf("%s: 別の Ingress には触らないはずが %v でした", name, err)
		}
	}
	now := metav1.Now()
	manifest, err := routes.ingressManifest(testRoute())
	if err != nil {
		test.Fatal(err)
	}
	manifest.DeletionTimestamp, manifest.Finalizers = &now, []string{"example.com/wait"}
	client, clientset = newTestClient(manifest)
	routes = NewRouteClient(client, "")
	if err := routes.ApplyRoute(test.Context(), testRoute(), alwaysWanted); !errors.Is(err, ErrIngressTerminating) {
		test.Errorf("消している途中は作り直せないはずが %v でした", err)
	}
	if err := routes.DeleteRoute(test.Context(), testRoute()); err != nil || len(actionNames(clientset)) != 0 {
		test.Errorf("もう一度消さないはずが %v、%v でした", actionNames(clientset), err)
	}
}
