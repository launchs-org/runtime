package cluster

import (
	"slices"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"

	"github.com/launchs-org/shared/kube"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/launchs-org/reconciler/cleanup/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// managedMeta は、実行基盤の印の付いた ObjectMeta。
func managedMeta(name, label, id string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Name: name, Namespace: "t-1", UID: "uid-1", Labels: map[string]string{sharedmodel.LabelManagedBy: sharedmodel.ManagedByValue, label: id}}
}

// TestClient_ListManaged は、印の付いたものだけを、種類ごとの ID と一緒に返し、持ち主のあるものと消えている途中のものを除くことを確かめる。
func TestClient_ListManaged(test *testing.T) {
	owned, going, unmarked := managedMeta("owned", sharedmodel.LabelWorkloadID, "w"), managedMeta("going", sharedmodel.LabelVolumeID, "v"), managedMeta("unmarked", sharedmodel.LabelVolumeID, "v")
	owned.OwnerReferences = []metav1.OwnerReference{{Name: "web"}}
	now := metav1.Now()
	going.DeletionTimestamp, going.Finalizers = &now, []string{"example.com/wait"}
	delete(unmarked.Labels, sharedmodel.LabelManagedBy)
	namespace := managedMeta("t-1", sharedmodel.LabelTenantID, "t")
	namespace.Namespace = ""
	client, _ := newTestClient(
		&corev1.Namespace{ObjectMeta: namespace}, &corev1.Service{ObjectMeta: owned},
		&corev1.PersistentVolumeClaim{ObjectMeta: going}, &corev1.PersistentVolumeClaim{ObjectMeta: unmarked},
		&networkingv1.Ingress{ObjectMeta: managedMeta("r-1", sharedmodel.LabelRouteID, "r")},
	)
	objects, err := client.ListManaged(test.Context())
	want := []model.ManagedObject{
		{Kind: model.ManagedTenant, Name: "t-1", UID: "uid-1", OwnerID: "t"}, {Kind: model.ManagedRoute, Namespace: "t-1", Name: "r-1", UID: "uid-1", OwnerID: "r"},
	}
	if err != nil || !slices.Equal(objects, want) {
		test.Errorf("%+v のはずが %+v、%v でした", want, objects, err)
	}
}

// TestClient_DeleteManaged は、すべての種類を、UID を条件に消すことを確かめる。
func TestClient_DeleteManaged(test *testing.T) {
	client, clientset := newTestClient()
	resources := map[model.ManagedKind]string{
		model.ManagedTenant: "namespaces", model.ManagedLongRunning: "deployments", model.ManagedJob: "jobs",
		model.ManagedService: "services", model.ManagedVolume: "persistentvolumeclaims", model.ManagedRoute: "ingresses",
	}
	for kind, resource := range resources {
		clientset.ClearActions()
		// もう無いもの(NotFound)は、失敗にしない
		if err := client.DeleteManaged(test.Context(), model.ManagedObject{Kind: kind, Namespace: "t-1", Name: "x", UID: "uid-1"}); err != nil {
			test.Errorf("%s: %v", kind, err)
		}
		action, ok := lastDelete(clientset)
		if !ok || action.GetResource().Resource != resource || string(*action.GetDeleteOptions().Preconditions.UID) != "uid-1" {
			test.Errorf("%s を UID を条件に消すはずが %+v でした", resource, action)
		}
	}
	if err := client.DeleteManaged(test.Context(), model.ManagedObject{Kind: "Unknown"}); err == nil {
		test.Error("知らない種類は失敗のはずです")
	}
}

// lastDelete は、最後の操作を、削除として返す。
func lastDelete(clientset *fake.Clientset) (clienttesting.DeleteActionImpl, bool) {
	actions := clientset.Actions()
	if len(actions) == 0 {
		return clienttesting.DeleteActionImpl{}, false
	}
	action, ok := actions[len(actions)-1].(clienttesting.DeleteActionImpl)
	return action, ok
}

// newTestClient は、client-go の偽物につないだ Client と、その偽物を返す。
func newTestClient(objects ...runtime.Object) (*Client, *fake.Clientset) {
	clientset := fake.NewClientset(objects...)
	return NewClient(kube.NewClientFromClientset(clientset, "https://test")), clientset
}
