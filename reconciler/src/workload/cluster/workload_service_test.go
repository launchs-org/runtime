package cluster

import (
	"slices"
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// rolledOut は、版 1(http 80 と udp 53)を反映し、入れ替えが終わった状態にして返す。
func rolledOut(test *testing.T) (*Client, *fake.Clientset) {
	test.Helper()
	client, clientset := newWorkloadClient()
	if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	changeStatus(test, clientset, "web", 2)
	recordFinished(test, client, clientset)
	return client, clientset
}

// withPorts は、版 2 で、ポートを入れ替えた Workload を返す。
func withPorts(ports ...model.Port) model.Workload {
	next := testWorkloadVersion(2)
	next.Spec.Ports = ports
	return next
}

// serviceTargets は、Service のポートの番号と targetPort を並べて返す。
func serviceTargets(test *testing.T, clientset *fake.Clientset) map[int32]string {
	test.Helper()
	service, err := clientset.CoreV1().Services(fixture.TenantID.Namespace()).Get(test.Context(), "web", metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	targets := map[int32]string{}
	for _, port := range service.Spec.Ports {
		targets[port.Port] = port.TargetPort.String()
	}
	return targets
}

// editService は、手で Service を変える。
func editService(test *testing.T, clientset *fake.Clientset, mutate func(service *corev1.Service)) {
	test.Helper()
	api := clientset.CoreV1().Services(fixture.TenantID.Namespace())
	service, err := api.Get(test.Context(), "web", metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	mutate(service)
	if _, err := api.Update(test.Context(), service, metav1.UpdateOptions{}); err != nil {
		test.Fatal(err)
	}
	clientset.ClearActions()
}

// TestClient_ApplyWorkloadServiceRollout は、ポートを変えるデプロイの間は今のポートも残し、入れ替えが終わってから新しい版だけにすることを確かめる。
func TestClient_ApplyWorkloadServiceRollout(test *testing.T) {
	changed := withPorts(model.Port{Name: "web", Number: 8080, Protocol: "http"})
	test.Run("入れ替えの間は、新しいポートに今のポートを足し、終わったら新しい版だけにする", func(test *testing.T) {
		client, clientset := rolledOut(test)
		if err := client.ApplyWorkload(test.Context(), changed, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		targets := serviceTargets(test, clientset)
		if len(targets) != 3 || targets[8080] != "t8080" || targets[80] != "t80" || targets[53] != "u53" {
			test.Fatalf("新しい 8080 と古い 80、53 が並ぶはずが %v でした", targets)
		}
		changeStatus(test, clientset, "web", 2) // 新しい版の入れ替えが終わった
		if err := client.ApplyWorkload(test.Context(), changed, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		if targets := serviceTargets(test, clientset); len(targets) != 1 || targets[8080] != "t8080" {
			test.Errorf("終わったら 8080 だけのはずが %v でした", targets)
		}
	})
	test.Run("手で足された、実行基盤が持たないポート(SCTP など)は、入れ替えの間に消える", func(test *testing.T) {
		client, clientset := rolledOut(test)
		editService(test, clientset, func(service *corev1.Service) {
			service.Spec.Ports = append(service.Spec.Ports, corev1.ServicePort{Name: "x", Port: 9999, Protocol: corev1.ProtocolSCTP, TargetPort: intstr.FromInt32(9999)})
		})
		if err := client.ApplyWorkload(test.Context(), changed, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		if targets := serviceTargets(test, clientset); len(targets) != 3 || targets[9999] != "" {
			test.Errorf("今の Service からは読まないので 9999 は消えるはずが %v でした", targets)
		}
	})
	test.Run("段階 2 の番号の targetPort は引き継がず、名前にそろえる", func(test *testing.T) {
		client, clientset := rolledOut(test)
		editService(test, clientset, func(service *corev1.Service) { service.Spec.Ports[0].TargetPort = intstr.FromInt32(80) })
		if err := client.ApplyWorkload(test.Context(), withPorts(model.Port{Name: "web", Number: 80, Protocol: "http"}), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		if got := serviceTargets(test, clientset)[80]; got != "t80" {
			test.Errorf("名前にそろうはずが %q でした", got)
		}
	})
}

// TestClient_ApplyWorkloadServiceRepair は、入れ替えの間でも、手で変えられた Service を直すことを確かめる。
func TestClient_ApplyWorkloadServiceRepair(test *testing.T) {
	changed := withPorts(model.Port{Name: "web", Number: 8080, Protocol: "http"})
	test.Run("targetPort だけが違う Service も、入れ替えの間に直す(その番号の名前でも番号でもないものだけ)", func(test *testing.T) {
		client, clientset := rolledOut(test)
		editService(test, clientset, func(service *corev1.Service) { service.Spec.Ports[0].TargetPort = intstr.FromString("u53") })
		if err := client.ApplyWorkload(test.Context(), changed, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		if got := serviceTargets(test, clientset)[80]; got != "t80" {
			test.Errorf("他のポートへ向けられた 80 は名前に直るはずが %q でした", got)
		}
	})
	test.Run("入れ替えの間でも、type、selector、externalIPs、nodePort、持ち主を直す", func(test *testing.T) {
		client, clientset := rolledOut(test)
		if err := client.ApplyWorkload(test.Context(), changed, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		editService(test, clientset, func(service *corev1.Service) {
			service.Spec.Type = corev1.ServiceTypeNodePort
			service.Spec.Selector = map[string]string{"app": "evil"}
			service.Spec.ExternalIPs = []string{"203.0.113.1"}
			service.Spec.Ports[0].NodePort = 30000
			service.OwnerReferences = nil
		})
		if err := client.ApplyWorkload(test.Context(), changed, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		service, _ := clientset.CoreV1().Services(fixture.TenantID.Namespace()).Get(test.Context(), "web", metav1.GetOptions{})
		if service.Spec.Type != corev1.ServiceTypeClusterIP || len(service.Spec.ExternalIPs) != 0 || service.Spec.Selector[sharedmodel.LabelWorkloadID] == "" ||
			service.Spec.Ports[0].NodePort != 0 || len(service.OwnerReferences) != 1 {
			test.Errorf("入れ替えの間も直るはずが %+v でした", service)
		}
	})
}

// TestPortKey_RolloutPorts は、新しい版のポートに、新しい版に無い古いポートだけを足し、名前と targetPort が番号の名前になることを確かめる。
func TestPortKey_RolloutPorts(test *testing.T) {
	wanted := []corev1.ServicePort{portKey{protocol: corev1.ProtocolTCP, number: 1}.servicePort()}
	test.Run("新しい版に無い古いポートだけを足す", func(test *testing.T) {
		got := rolloutPorts(wanted, []portKey{{corev1.ProtocolTCP, 1}, {corev1.ProtocolTCP, 2}, {corev1.ProtocolUDP, 2}})
		if len(got) != 3 || got[0].Port != 1 || got[1].Name != "t2" || got[2].Name != "u2" || got[2].TargetPort != intstr.FromString("u2") {
			test.Errorf("新しい版を先頭に、重ならない古いポートを足すはずが %+v でした", got)
		}
	})
	test.Run("古いポートが無ければ、新しい版だけ(元の並びは変えない)", func(test *testing.T) {
		if got := rolloutPorts(wanted, nil); len(got) != 1 || got[0].Port != 1 {
			test.Errorf("新しい版だけのはずが %+v でした", got)
		}
	})
}

// TestClient_ApplyWorkloadRemovesService は、ポートの無い版になったら、入れ替えが終わってから、この Workload の Service だけを、
// UID と resourceVersion を条件に消すことを確かめる。
func TestClient_ApplyWorkloadRemovesService(test *testing.T) {
	portless := withPorts()
	test.Run("入れ替えが終わるまでは消さず、終わったら UID と resourceVersion を条件にして消す", func(test *testing.T) {
		client, clientset := rolledOut(test)
		api := clientset.CoreV1().Services(fixture.TenantID.Namespace())
		editService(test, clientset, func(service *corev1.Service) { service.UID, service.ResourceVersion = "service-uid", "rv-7" })
		if err := client.ApplyWorkload(test.Context(), portless, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		if _, err := api.Get(test.Context(), "web", metav1.GetOptions{}); err != nil {
			test.Fatalf("入れ替えの間は Service が残るはずが %v でした", err)
		}
		if slices.Contains(fixture.ActionNames(clientset), "delete services") {
			test.Fatal("入れ替えが終わる前に消してはいけません")
		}
		changeStatus(test, clientset, "web", 2)
		clientset.ClearActions()
		if err := client.ApplyWorkload(test.Context(), portless, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		var options metav1.DeleteOptions
		for _, action := range clientset.Actions() {
			if deletion, ok := action.(clienttesting.DeleteAction); ok && deletion.GetResource().Resource == "services" {
				options = deletion.GetDeleteOptions()
			}
		}
		if options.Preconditions == nil || options.Preconditions.UID == nil || *options.Preconditions.UID != "service-uid" {
			test.Errorf("UID を条件に消すはずが %+v でした", options)
		}
		if options.Preconditions == nil || options.Preconditions.ResourceVersion == nil || *options.Preconditions.ResourceVersion != "rv-7" {
			test.Errorf("resourceVersion を条件に消すはずが %+v でした", options)
		}
		if _, err := api.Get(test.Context(), "web", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
			test.Errorf("Service が消えているはずが %v でした", err)
		}
	})
}

// TestClient_ApplyWorkloadKeepsForeignService は、この Workload のものでない Service を消さないことを確かめる。
func TestClient_ApplyWorkloadKeepsForeignService(test *testing.T) {
	portless := withPorts()
	test.Run("同じ名前でも、この Workload のものでない Service は消さない", func(test *testing.T) {
		client, clientset := rolledOut(test)
		editService(test, clientset, func(service *corev1.Service) { service.Labels[sharedmodel.LabelWorkloadID] = "someone-else" })
		if err := client.ApplyWorkload(test.Context(), portless, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		changeStatus(test, clientset, "web", 2)
		if err := client.ApplyWorkload(test.Context(), portless, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		if slices.Contains(fixture.ActionNames(clientset), "delete services") {
			test.Error("他の Workload の Service は消さないはずです")
		}
	})
}

// TestClient_ApplyWorkloadNoServiceToRemove は、消す Service が無ければ、削除を呼ばないことを確かめる。
func TestClient_ApplyWorkloadNoServiceToRemove(test *testing.T) {
	client, clientset := newWorkloadClient()
	if err := client.ApplyWorkload(test.Context(), withPorts(), testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	if slices.Contains(fixture.ActionNames(clientset), "delete services") {
		test.Error("消すものが無いので、削除は呼ばないはずです")
	}
}
