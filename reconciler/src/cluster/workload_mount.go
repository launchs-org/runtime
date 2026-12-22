package cluster

import (
	"fmt"

	corev1 "k8s.io/api/core/v1"

	"github.com/launchs-org/reconciler/model"
)

// persistentVolumes は、Volume(PVC)をコンテナにマウントする設定を返す。
// 同じ Volume を2か所に置く場合は、Pod のボリュームは1つにする。mounts が無ければ何も返さない
// (Volume を使わない Workload の manifest を変えないため)。
func persistentVolumes(workload model.Workload) ([]corev1.Volume, []corev1.VolumeMount) {
	var volumes []corev1.Volume
	var mounts []corev1.VolumeMount
	names := map[string]string{} // Volume の name → Pod のボリュームの名前
	for _, mount := range workload.Spec.Mounts {
		name, found := names[mount.Volume]
		if !found {
			name = fmt.Sprintf("vol-%d", len(volumes))
			names[mount.Volume] = name
			volumes = append(volumes, corev1.Volume{Name: name, VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: mount.Volume},
			}})
		}
		mounts = append(mounts, corev1.VolumeMount{Name: name, MountPath: mount.Path, ReadOnly: mount.ReadOnly})
	}
	return volumes, mounts
}
