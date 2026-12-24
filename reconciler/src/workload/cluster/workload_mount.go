package cluster

import (
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"

	"github.com/launchs-org/reconciler/workload/model"
)

// volumeGroup は、Volume をマウントする Pod のプロセスに足すグループ(fsGroup)。
const volumeGroup = int64(2000)

// keepExclusive は、今の Deployment が Volume を使っているときの置き換えを Recreate にする。
// 次の版が Volume を使わなくても、ローリング更新では古い Pod が書き続けたまま新しい Pod が動くため。
// この後、Volume を使う別の Workload が動き出しても、古い Pod と同時に書かないようにする。
func keepExclusive(existing, desired *appsv1.Deployment) {
	for _, volume := range existing.Spec.Template.Spec.Volumes {
		if volume.PersistentVolumeClaim != nil {
			desired.Spec.Strategy = appsv1.DeploymentStrategy{Type: appsv1.RecreateDeploymentStrategyType}
			return
		}
	}
}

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
