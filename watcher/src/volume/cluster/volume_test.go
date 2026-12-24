package cluster

import (
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/launchs-org/shared/kube"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/volume/model"
)

// TestClient_ObserveVolume は、PVC の容量と状態を読むこと、持ち主の違うものは失敗にすることを確かめる。
func TestClient_ObserveVolume(test *testing.T) {
	volume := model.Volume{ID: "0190a1b2-0000-7000-8000-0000000000cc", TenantID: "0190a1b2-0000-7000-8000-0000000000bb", Name: "data"}
	claim := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "data", Namespace: volume.Namespace(), Labels: map[string]string{
			sharedmodel.LabelManagedBy: sharedmodel.ManagedByValue, sharedmodel.LabelVolumeID: volume.ID.String(),
		}},
		Spec: corev1.PersistentVolumeClaimSpec{Resources: corev1.VolumeResourceRequirements{
			Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("3Gi")},
		}},
		Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound, Capacity: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("2Gi")}},
	}
	client, _ := newTestClient(claim)
	observation, err := client.ObserveVolume(test.Context(), volume)
	if err != nil || !observation.Found || !observation.Bound || observation.Lost || observation.RequestedGiB != 3 || observation.CapacityGiB != 2 {
		test.Fatalf("要求 3、容量 2 の Bound のはずが %+v、%v でした", observation, err)
	}
	client, _ = newTestClient()
	if observation, err = client.ObserveVolume(test.Context(), volume); err != nil || observation.Found {
		test.Errorf("無いはずが %+v、%v でした", observation, err)
	}
	claim.Labels = nil
	client, _ = newTestClient(claim)
	if observation, err = client.ObserveVolume(test.Context(), volume); err != nil || !observation.Foreign || observation.Found {
		test.Errorf("別の PVC のはずが %+v、%v でした", observation, err)
	}
}

// newTestClient は、client-go の偽物につないだ Client と、その偽物を返す。
func newTestClient(objects ...runtime.Object) (*Client, *fake.Clientset) {
	clientset := fake.NewClientset(objects...)
	return &Client{Client: kube.NewClientFromClientset(clientset, "https://test")}, clientset
}
