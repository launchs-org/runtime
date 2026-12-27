package cluster

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/utils/ptr"

	sharedmodel "github.com/launchs-org/shared/model"
)

// rootlessBuildSeccompProfile は、ノードの seccomp の置き場所(kubelet の seccomp ディレクトリ)からの相対パス。
// ファイルは deploy/base/node-setup の DaemonSet がノードに置く。
const rootlessBuildSeccompProfile = "launchs/rootless-build.json"

// applyProfile は、profile に応じて Pod の権限を緩める。
//
// Unconfined ではなく Localhost にするのは、namespace の Pod Security(baseline)を緩めずに済むため。
// ノードにファイルが無ければ、コンテナは作られず(CreateContainerError)、job は timeout_seconds まで始まらない
// (黙って緩い設定や、ふつうの設定で動くことはない)。
func applyProfile(pod *corev1.PodSpec, profile sharedmodel.Profile) {
	if profile != sharedmodel.ProfileRootlessBuild {
		return
	}
	pod.SecurityContext.SeccompProfile = &corev1.SeccompProfile{
		Type: corev1.SeccompProfileTypeLocalhost, LocalhostProfile: ptr.To(rootlessBuildSeccompProfile),
	}
}
