package cluster

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/volume/model"
)

// ObserveVolume は、Volume の PVC を読んで、様子を返す(読むだけ)。
func (client *Client) ObserveVolume(ctx context.Context, volume model.Volume) (model.VolumeObservation, error) {
	claim, err := client.Clientset().CoreV1().PersistentVolumeClaims(volume.Namespace()).Get(ctx, volume.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return model.VolumeObservation{}, nil
	}
	if err != nil {
		return model.VolumeObservation{}, fmt.Errorf("PVC の取得: %w", err)
	}
	// 持ち主の違うものは、この Volume の PVC ではない。失敗にすると、削除中の行が消せなくなるので、様子として返す
	if !volume.ID.OwnedBy(claim.Labels) {
		return model.VolumeObservation{Foreign: true}, nil
	}
	return model.VolumeObservation{
		Found: true, Terminating: claim.DeletionTimestamp != nil, Bound: claim.Status.Phase == corev1.ClaimBound, Lost: claim.Status.Phase == corev1.ClaimLost,
		RequestedGiB: wholeGiB(claim.Spec.Resources.Requests[corev1.ResourceStorage]),
		CapacityGiB:  wholeGiB(claim.Status.Capacity[corev1.ResourceStorage]),
		ResizeError:  claim.Annotations[sharedmodel.AnnotationResizeError],
	}, nil
}

// wholeGiB は、量を GiB の整数にする(端数は切り捨てる)。
func wholeGiB(quantity resource.Quantity) int {
	return int(quantity.Value() >> 30)
}
