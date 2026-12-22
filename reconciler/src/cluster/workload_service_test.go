package cluster

import (
	"slices"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	sharedmodel "github.com/launchs-org/shared/model"
)

// TestClient_ApplyWorkloadRemovesService は、ポートの無い版になったら、この Workload の Service だけを、UID を条件に消すことを確かめる。
func TestClient_ApplyWorkloadRemovesService(test *testing.T) {
	portless := testWorkloadVersion(2)
	portless.Spec.Ports = nil
	prepare := func(test *testing.T) (*Client, *fake.Clientset) {
		test.Helper()
		client, clientset := newWorkloadClient()
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, alwaysWanted); err != nil {
			test.Fatal(err)
		}
		changeStatus(test, clientset, "web", 2)
		return client, clientset
	}
	test.Run("この Workload の Service は、読んだ UID を条件にして消す", func(test *testing.T) {
		client, clientset := prepare(test)
		api := clientset.CoreV1().Services(testTenant().Namespace())
		service, _ := api.Get(test.Context(), "web", metav1.GetOptions{})
		service.UID = "service-uid"
		if _, err := api.Update(test.Context(), service, metav1.UpdateOptions{}); err != nil {
			test.Fatal(err)
		}
		clientset.ClearActions()
		if err := client.ApplyWorkload(test.Context(), portless, testOpen, alwaysWanted); err != nil {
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
		if _, err := api.Get(test.Context(), "web", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
			test.Errorf("Service が消えているはずが %v でした", err)
		}
	})
	test.Run("同じ名前でも、この Workload のものでない Service は消さない", func(test *testing.T) {
		client, clientset := prepare(test)
		api := clientset.CoreV1().Services(testTenant().Namespace())
		service, _ := api.Get(test.Context(), "web", metav1.GetOptions{})
		service.Labels[sharedmodel.LabelWorkloadID] = "someone-else"
		if _, err := api.Update(test.Context(), service, metav1.UpdateOptions{}); err != nil {
			test.Fatal(err)
		}
		clientset.ClearActions()
		if err := client.ApplyWorkload(test.Context(), portless, testOpen, alwaysWanted); err != nil {
			test.Fatal(err)
		}
		if slices.Contains(actionNames(clientset), "delete services") {
			test.Error("他の Workload の Service は消さないはずです")
		}
	})
}

// TestClient_ApplyWorkloadNoServiceToRemove は、消す Service が無ければ、削除を呼ばないことを確かめる。
func TestClient_ApplyWorkloadNoServiceToRemove(test *testing.T) {
	portless := testWorkloadVersion(2)
	portless.Spec.Ports = nil
	client, clientset := newWorkloadClient()
	if err := client.ApplyWorkload(test.Context(), portless, testOpen, alwaysWanted); err != nil {
		test.Fatal(err)
	}
	if slices.Contains(actionNames(clientset), "delete services") {
		test.Error("消すものが無いので、削除は呼ばないはずです")
	}
}
