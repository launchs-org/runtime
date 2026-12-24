package cluster

import (
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/launchs-org/shared/kube"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/tenant/model"
)

// newTestClient は、client-go の偽物につないだ Client と、その偽物を返す。
func newTestClient(objects ...runtime.Object) (*Client, *fake.Clientset) {
	clientset := fake.NewClientset(objects...)
	return &Client{Client: kube.NewClientFromClientset(clientset, "https://test")}, clientset
}

// TestClient_Observe は、あるものと無いものを読み分けることと、読むだけであることを確かめる。
func TestClient_Observe(test *testing.T) {
	tenant := model.Tenant{ID: "abc"}
	namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "t-abc"}}
	quota := &corev1.ResourceQuota{ObjectMeta: metav1.ObjectMeta{Name: sharedmodel.TenantObjectName, Namespace: "t-abc"}}
	policy := &networkingv1.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Name: sharedmodel.TenantObjectName, Namespace: "t-abc"}}
	terminating := namespace.DeepCopy()
	terminating.Status.Phase = corev1.NamespaceTerminating

	cases := []struct {
		name    string
		objects []runtime.Object
		want    model.TenantObservation
	}{
		{"何も無い", nil, model.TenantObservation{}},
		{"namespace だけある", []runtime.Object{namespace}, model.TenantObservation{NamespaceExists: true}},
		{"3つともある", []runtime.Object{namespace, quota, policy}, model.TenantObservation{NamespaceExists: true, QuotaExists: true, PolicyExists: true}},
		{"namespace を消している途中", []runtime.Object{terminating, quota}, model.TenantObservation{NamespaceExists: true, NamespaceTerminating: true, QuotaExists: true}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			client, clientset := newTestClient(testCase.objects...)
			got, err := client.Observe(test.Context(), tenant)
			if err != nil || got != testCase.want {
				test.Errorf("%+v のはずが %+v、%v でした", testCase.want, got, err)
			}
			for _, action := range clientset.Actions() {
				if action.GetVerb() != "get" {
					test.Errorf("watcher は読むだけのはずが %s でした", action.GetVerb())
				}
			}
		})
	}
}

// TestClient_ObserveErrors は、読み込みの失敗を、無いことにせず返すことを確かめる。
func TestClient_ObserveErrors(test *testing.T) {
	boom := errors.New("API サーバーに届きません")
	for _, resource := range []string{"namespaces", "resourcequotas", "networkpolicies"} {
		test.Run(resource+" の取得に失敗したら、エラーを返す", func(test *testing.T) {
			namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "t-abc"}}
			client, clientset := newTestClient(namespace)
			clientset.PrependReactor("get", resource, func(clienttesting.Action) (bool, runtime.Object, error) { return true, nil, boom })
			if _, err := client.Observe(test.Context(), model.Tenant{ID: "abc"}); !errors.Is(err, boom) {
				test.Errorf("元のエラーを包むはずが %v でした", err)
			}
		})
	}
}
