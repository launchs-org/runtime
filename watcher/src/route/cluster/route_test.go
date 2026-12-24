package cluster

import (
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/launchs-org/shared/kube"

	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/route/model"
)

// TestClient_ObserveRoute は、Ingress の世代を読むこと、読めない世代と持ち主の違うものの扱いを確かめる。
func TestClient_ObserveRoute(test *testing.T) {
	route := model.Route{ID: "0190a1b2-0000-7000-8000-0000000000d1", TenantID: "0190a1b2-0000-7000-8000-0000000000bb"}
	owned := map[string]string{sharedmodel.LabelManagedBy: sharedmodel.ManagedByValue, sharedmodel.LabelRouteID: route.ID.String()}
	cases := []struct {
		name        string
		labels      map[string]string
		annotations map[string]string
		want        model.IngressObservation
	}{
		{name: "世代を読む", labels: owned, annotations: map[string]string{sharedmodel.AnnotationRouteGeneration: "3"}, want: model.IngressObservation{Found: true, Generation: 3}},
		{name: "注釈が無ければ 0", labels: owned, want: model.IngressObservation{Found: true}},
		{name: "別の Ingress", want: model.IngressObservation{Foreign: true}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			client, _ := newTestClient(&networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{
				Name: route.ID.ObjectName(), Namespace: route.Namespace(), Labels: testCase.labels, Annotations: testCase.annotations,
			}})
			if got, err := client.ObserveRoute(test.Context(), route); err != nil || got != testCase.want {
				test.Errorf("%+v のはずが %+v、%v でした", testCase.want, got, err)
			}
		})
	}
	client, _ := newTestClient()
	if got, err := client.ObserveRoute(test.Context(), route); err != nil || got.Found {
		test.Errorf("無いはずが %+v、%v でした", got, err)
	}
}

// newTestClient は、client-go の偽物につないだ Client と、その偽物を返す。
func newTestClient(objects ...runtime.Object) (*Client, *fake.Clientset) {
	clientset := fake.NewClientset(objects...)
	return &Client{Client: kube.NewClientFromClientset(clientset, "https://test")}, clientset
}
