package cluster

import (
	"context"
	"errors"
	"slices"
	"testing"

	"k8s.io/client-go/kubernetes/fake"

	"github.com/launchs-org/reconciler/base/fixture"
	"github.com/launchs-org/shared/kube"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clienttesting "k8s.io/client-go/testing"

	"github.com/launchs-org/reconciler/volume/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// testVolume は、テストの Volume。
func testVolume() model.Volume {
	return model.Volume{ID: "0190a1b2-0000-7000-8000-0000000000cc", TenantID: fixture.TenantID, Name: "data", SizeGiB: 2}
}

// claimOf は、偽物の PVC を読む。
func claimOf(test *testing.T, client *kube.Client) *corev1.PersistentVolumeClaim {
	test.Helper()
	claim, err := client.Clientset().CoreV1().PersistentVolumeClaims(testVolume().Namespace()).Get(test.Context(), "data", metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	return claim
}

// bind は、偽物の PVC を Bound にする。
func bind(test *testing.T, client *kube.Client) {
	test.Helper()
	claim := claimOf(test, client)
	claim.Status.Phase = corev1.ClaimBound
	if _, err := client.Clientset().CoreV1().PersistentVolumeClaims(claim.Namespace).UpdateStatus(test.Context(), claim, metav1.UpdateOptions{}); err != nil {
		test.Fatal(err)
	}
}

// TestVolumeClient_ApplyVolume は、PVC の形(専有と共有、ストレージクラス)、増やすだけであることを確かめる。
func TestVolumeClient_ApplyVolume(test *testing.T) {
	client, clientset := newTestClient()
	volumes := NewVolumeClient(client, "", "longhorn")
	if err := volumes.ApplyVolume(test.Context(), testVolume(), fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	claim := claimOf(test, client)
	if claim.Spec.StorageClassName != nil || claim.Spec.AccessModes[0] != corev1.ReadWriteOnce ||
		claim.Spec.Resources.Requests.Storage().String() != "2Gi" || !testVolume().ID.OwnedBy(claim.Labels) {
		test.Errorf("専有の PVC の形が違います: %+v", claim)
	}
	shared := testVolume()
	shared.Shared = true
	if built := volumes.claimManifest(shared); built.Spec.AccessModes[0] != corev1.ReadWriteMany || *built.Spec.StorageClassName != "longhorn" {
		test.Errorf("共有の PVC の形が違います: %+v", built.Spec)
	}

	// 同じ大きさ、小さい大きさでは何も書かない
	before := len(fixture.ActionNames(clientset))
	smaller := testVolume()
	smaller.SizeGiB = 1
	for _, volume := range []model.Volume{testVolume(), smaller} {
		if err := volumes.ApplyVolume(test.Context(), volume, fixture.AlwaysWanted); err != nil || len(fixture.ActionNames(clientset)) != before {
			test.Fatalf("何も書かないはずが %v、%v でした", fixture.ActionNames(clientset), err)
		}
	}
	bigger := testVolume()
	bigger.SizeGiB = 5
	// ディスクができる前(Bound でない)は変えない
	if err := volumes.ApplyVolume(test.Context(), bigger, fixture.AlwaysWanted); err != nil || claimOf(test, client).Spec.Resources.Requests.Storage().String() != "2Gi" {
		test.Fatalf("Bound でなければ 2Gi のままのはずが %v でした", err)
	}
	bind(test, client)
	if err := volumes.ApplyVolume(test.Context(), bigger, fixture.AlwaysWanted); err != nil || claimOf(test, client).Spec.Resources.Requests.Storage().String() != "5Gi" {
		test.Errorf("5Gi に増えるはずが %v でした", err)
	}
}

// TestVolumeClient_ApplyVolumeRefused は、増やすのを断られたら、理由を注釈に残すことを確かめる。
func TestVolumeClient_ApplyVolumeRefused(test *testing.T) {
	client, clientset := newTestClient()
	volumes := NewVolumeClient(client, "local-path", "")
	if err := volumes.ApplyVolume(test.Context(), testVolume(), fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	bind(test, client)
	quota := true // 1回目は上限超過、その後はストレージが対応していない
	clientset.PrependReactor("update", "persistentvolumeclaims", func(action clienttesting.Action) (bool, runtime.Object, error) {
		claim := action.(clienttesting.UpdateAction).GetObject().(*corev1.PersistentVolumeClaim)
		size := claim.Spec.Resources.Requests[corev1.ResourceStorage]
		if size.Cmp(resource.MustParse("2Gi")) > 0 && quota {
			return true, nil, apierrors.NewForbidden(corev1.Resource("persistentvolumeclaims"), "data", errors.New("exceeded quota: launchs-tenant"))
		}
		if size.Cmp(resource.MustParse("2Gi")) > 0 {
			return true, nil, apierrors.NewForbidden(corev1.Resource("persistentvolumeclaims"), "data", errors.New("対応していません"))
		}
		return false, nil, nil
	})
	bigger := testVolume()
	bigger.SizeGiB = 5
	if err := volumes.ApplyVolume(test.Context(), bigger, fixture.AlwaysWanted); err == nil || claimOf(test, client).Annotations[sharedmodel.AnnotationResizeError] != "" {
		test.Fatalf("上限超過は、理由を付けずに失敗のはずが %v でした", err)
	}
	quota = false
	for range 2 {
		if err := volumes.ApplyVolume(test.Context(), bigger, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
	}
	claim := claimOf(test, client)
	if claim.Annotations[sharedmodel.AnnotationResizeError] == "" || claim.Spec.Resources.Requests.Storage().String() != "2Gi" {
		test.Errorf("理由の注釈と 2Gi のはずが %+v でした", claim)
	}
}

// TestVolumeClient_Guards は、行が無いとき、他のものがあるとき、削除を確かめる。
func TestVolumeClient_Guards(test *testing.T) {
	client, clientset := newTestClient()
	volumes := NewVolumeClient(client, "", "")
	if err := volumes.ApplyVolume(test.Context(), testVolume(), fixture.Guard(false, nil)); err != nil || len(fixture.ActionNames(clientset)) != 0 {
		test.Errorf("行が消えていれば作らないはずが %v、%v でした", fixture.ActionNames(clientset), err)
	}
	failure := errors.New("DB の失敗")
	if err := volumes.ApplyVolume(test.Context(), testVolume(), func(context.Context) (bool, error) { return false, failure }); !errors.Is(err, failure) {
		test.Errorf("確認の失敗のはずが %v でした", err)
	}
	if err := volumes.DeleteVolume(test.Context(), testVolume()); err != nil {
		test.Errorf("無ければ何もしないはずが %v でした", err)
	}
	if err := volumes.ApplyVolume(test.Context(), testVolume(), fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	other := testVolume()
	other.ID = "0190a1b2-0000-7000-8000-0000000000dd"
	if err := volumes.ApplyVolume(test.Context(), other, fixture.AlwaysWanted); !errors.Is(err, ErrClaimNotOwned) {
		test.Errorf("ErrClaimNotOwned のはずが %v でした", err)
	}
	if err := volumes.DeleteVolume(test.Context(), other); !errors.Is(err, ErrClaimNotOwned) {
		test.Errorf("他のものは消さないはずが %v でした", err)
	}
	if err := volumes.DeleteVolume(test.Context(), testVolume()); err != nil || !slices.Contains(fixture.ActionNames(clientset), "delete persistentvolumeclaims") {
		test.Errorf("消すはずが %v でした", err)
	}
}

// newTestClient は、client-go の偽物につないだクライアントと、その偽物を返す。
func newTestClient(objects ...runtime.Object) (*kube.Client, *fake.Clientset) {
	clientset := fake.NewClientset(objects...)
	return kube.NewClientFromClientset(clientset, "https://test"), clientset
}
