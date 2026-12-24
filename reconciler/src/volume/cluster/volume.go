// Package cluster は、Volume のための Kubernetes の操作を持つ。
package cluster

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/launchs-org/reconciler/base/rule"
	"github.com/launchs-org/shared/kube"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/volume/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// resizeRefused は、容量を増やすのを断られたときに、PVC の注釈に書く文(Volume の reason になる)。
const resizeRefused = "このストレージは容量を増やせません"

var (
	// ErrClaimNotOwned は、同じ名前の PVC があるが、この Volume のものではないことを表す。
	ErrClaimNotOwned = errors.New("この Volume の PVC ではありません")
	// ErrClaimTerminating は、PVC を消している途中で、まだ作り直せないことを表す。
	ErrClaimTerminating = errors.New("PVC を消している途中です")
)

// VolumeClient は、Volume を PVC にする操作。
type VolumeClient struct {
	client      *kube.Client
	class       string // 専有の Volume のストレージクラス。空ならクラスタの既定
	sharedClass string // 共有の Volume のストレージクラス。空ならクラスタの既定
}

// NewVolumeClient は VolumeClient を作る。
func NewVolumeClient(client *kube.Client, class, sharedClass string) *VolumeClient {
	return &VolumeClient{client: client, class: class, sharedClass: sharedClass}
}

// claimManifest は、Volume の PVC を組み立てる。名前は Volume の name。
func (volumes *VolumeClient) claimManifest(volume model.Volume) *corev1.PersistentVolumeClaim {
	mode, class := corev1.ReadWriteOnce, volumes.class
	if volume.Shared {
		mode, class = corev1.ReadWriteMany, volumes.sharedClass
	}
	claim := &corev1.PersistentVolumeClaim{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "PersistentVolumeClaim"},
		ObjectMeta: metav1.ObjectMeta{Name: volume.Name, Namespace: volume.Namespace(), Labels: map[string]string{
			sharedmodel.LabelManagedBy: sharedmodel.ManagedByValue,
			sharedmodel.LabelTenantID:  volume.TenantID.String(),
			sharedmodel.LabelVolumeID:  volume.ID.String(),
		}},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{mode},
			Resources:   corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: gibibytes(volume.SizeGiB)}},
		},
	}
	// 空なら付けない(付けないと、クラスタの既定のストレージクラスになる。空の文字列を付けると、動的に作られない)
	if class != "" {
		claim.Spec.StorageClassName = &class
	}
	return claim
}

// gibibytes は、GiB の数を Kubernetes の量にする。
func gibibytes(value int) resource.Quantity {
	return *resource.NewQuantity(int64(value)<<30, resource.BinarySI)
}

// ApplyVolume は、PVC を作るか、容量を増やす。作る直前に stillWanted で行がまだあるかを確かめる
// (一覧を読んだ後で消された Volume の PVC を作らないため)。容量のほかは変えられないので、触らない。
func (volumes *VolumeClient) ApplyVolume(ctx context.Context, volume model.Volume, stillWanted rule.CreateGuard) error {
	api := volumes.client.Clientset().CoreV1().PersistentVolumeClaims(volume.Namespace())
	existing, err := api.Get(ctx, volume.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		wanted, err := stillWanted(ctx)
		if err != nil {
			return fmt.Errorf("作る前の確認: %w", err)
		}
		if !wanted {
			return nil
		}
		if _, err := api.Create(ctx, volumes.claimManifest(volume), metav1.CreateOptions{}); err != nil {
			return fmt.Errorf("PVC の作成: %w", err)
		}
		slog.InfoContext(ctx, "PVC を作りました", "volume_id", volume.ID.String(), "tenant_id", volume.TenantID.String())
		return nil
	}
	if err != nil {
		return fmt.Errorf("PVC の取得: %w", err)
	}
	if err := checkClaimOwner(existing, volume); err != nil {
		return err
	}
	current := existing.Spec.Resources.Requests[corev1.ResourceStorage]
	want := gibibytes(volume.SizeGiB)
	// ディスクがまだ無い(Bound でない)PVC は、容量を変えられない(Kubernetes が断る)。ディスクができてから増やす
	if want.Cmp(current) <= 0 || existing.Status.Phase != corev1.ClaimBound {
		return nil
	}
	return volumes.expand(ctx, volume, existing, want)
}

// expand は、PVC の容量を増やす。Kubernetes に断られた(ストレージが対応していない)ときは、理由を注釈に残す。
// ストレージの設定が後で変わることがあるので、次の回もまた試す。
func (volumes *VolumeClient) expand(ctx context.Context, volume model.Volume, existing *corev1.PersistentVolumeClaim, want resource.Quantity) error {
	api := volumes.client.Clientset().CoreV1().PersistentVolumeClaims(volume.Namespace())
	grown := existing.DeepCopy()
	grown.Spec.Resources.Requests[corev1.ResourceStorage] = want
	delete(grown.Annotations, sharedmodel.AnnotationResizeError)
	_, err := api.Update(ctx, grown, metav1.UpdateOptions{})
	switch {
	case err == nil:
		slog.InfoContext(ctx, "PVC の容量を増やします", "volume_id", volume.ID.String(), "size_gib", volume.SizeGiB)
		return nil
	// Tenant の上限(ResourceQuota)の超過も Forbidden になる。ストレージのせいではないので、理由を付けずにやり直す
	case !apierrors.IsForbidden(err) && !apierrors.IsInvalid(err), strings.Contains(err.Error(), "exceeded quota"):
		return fmt.Errorf("PVC の容量の変更: %w", err)
	case existing.Annotations[sharedmodel.AnnotationResizeError] != "":
		return nil
	}
	slog.WarnContext(ctx, "PVC の容量を増やせませんでした", "volume_id", volume.ID.String(), "error", err)
	marked := existing.DeepCopy()
	if marked.Annotations == nil {
		marked.Annotations = map[string]string{}
	}
	marked.Annotations[sharedmodel.AnnotationResizeError] = resizeRefused
	if _, err := api.Update(ctx, marked, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("PVC の注釈の更新: %w", err)
	}
	return nil
}

// checkClaimOwner は、PVC がこの Volume のもので、消している途中でないことを確かめる。
func checkClaimOwner(claim *corev1.PersistentVolumeClaim, volume model.Volume) error {
	if !volume.ID.OwnedBy(claim.Labels) {
		return fmt.Errorf("PVC %s: %w", volume.Name, ErrClaimNotOwned)
	}
	if claim.DeletionTimestamp != nil {
		return fmt.Errorf("PVC %s: %w", volume.Name, ErrClaimTerminating)
	}
	return nil
}

// DeleteVolume は PVC を消す。データも消える。無ければ何もしない。この Volume のものでなければ触らない。
func (volumes *VolumeClient) DeleteVolume(ctx context.Context, volume model.Volume) error {
	api := volumes.client.Clientset().CoreV1().PersistentVolumeClaims(volume.Namespace())
	existing, err := api.Get(ctx, volume.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("PVC の取得: %w", err)
	}
	if !volume.ID.OwnedBy(existing.Labels) {
		return fmt.Errorf("PVC %s: %w", volume.Name, ErrClaimNotOwned)
	}
	if existing.DeletionTimestamp != nil {
		return nil
	}
	options := metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &existing.UID}}
	if err := api.Delete(ctx, volume.Name, options); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("PVC の削除: %w", err)
	}
	slog.InfoContext(ctx, "PVC の削除を指示しました", "volume_id", volume.ID.String(), "tenant_id", volume.TenantID.String())
	return nil
}
