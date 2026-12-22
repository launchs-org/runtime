package cluster

import (
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"

	sharedmodel "github.com/launchs-org/shared/model"
)

// deploymentDrift は、今の Deployment と、あるべき姿の違い。
type deploymentDrift struct {
	hashChanged bool // 注釈のハッシュが、あるべき姿のものと違う(新しい版か、作り方が変わった)
	changed     bool // 置き換えが要る違い(ハッシュ、台数、手で変えられた項目のどれか)
}

// detectDrift は、今の Deployment を、あるべき姿と比べる。
//
// ハッシュの注釈は、実行基盤が最後に送った内容を示す。これに加えて spec を比べるのは、kubectl などで手で変えられた項目
// (イメージ、環境変数、台数、一時停止など)を、注釈を変えずに直されても戻すため。
// DeepDerivative は、あるべき姿で空の項目を無視する(Kubernetes が埋める既定値を、違いとして数えないため)ので、
// 空や false や 0 が「あるべき値」の項目は、別に比べる。
func detectDrift(existing, desired *appsv1.Deployment, hash string) deploymentDrift {
	drift := deploymentDrift{hashChanged: existing.Annotations[sharedmodel.AnnotationManifestHash] != hash}
	drift.changed = drift.hashChanged || specDrifted(existing, desired) || !labelsContain(existing.Labels, desired.Labels)
	return drift
}

// labelsContain は、今のラベルに、あるべきラベルがすべて、同じ値であるかを返す(Kubernetes が足したラベルは気にしない)。
func labelsContain(actual, wanted map[string]string) bool {
	for key, value := range wanted {
		if actual[key] != value {
			return false
		}
	}
	return true
}

// specDrifted は、spec の、あるべき姿との違いを返す。selector は変えられないので比べない。
func specDrifted(existing, desired *appsv1.Deployment) bool {
	wanted := desired.Spec.DeepCopy()
	wanted.Selector = nil
	if !equality.Semantic.DeepDerivative(wanted, &existing.Spec) {
		return true
	}
	return zeroValueDrifted(existing, desired)
}

// zeroValueDrifted は、DeepDerivative が見ない、0 や false や空が正しい項目の違いを返す。
func zeroValueDrifted(existing, desired *appsv1.Deployment) bool {
	actual, wanted := &existing.Spec, &desired.Spec
	if actualReplicas(existing) != int(*wanted.Replicas) ||
		pointerDiffers(actual.RevisionHistoryLimit, wanted.RevisionHistoryLimit) ||
		actual.Paused != wanted.Paused ||
		pointerDiffers(actual.Template.Spec.AutomountServiceAccountToken, wanted.Template.Spec.AutomountServiceAccountToken) ||
		pointerDiffers(actual.Template.Spec.EnableServiceLinks, wanted.Template.Spec.EnableServiceLinks) ||
		pointerDiffers(actual.Template.Spec.TerminationGracePeriodSeconds, wanted.Template.Spec.TerminationGracePeriodSeconds) {
		return true
	}
	return podSpecAdded(&actual.Template.Spec, &wanted.Template.Spec)
}

// podSpecAdded は、あるべき姿に無いのに、今の Pod のひな形にある項目(手で足されたもの)を返す。
// ホストの名前空間の共有、初期化コンテナ、環境変数、ボリュームなど。あるべき姿が空の項目は DeepDerivative が見ないため。
func podSpecAdded(actual, wanted *corev1.PodSpec) bool {
	if actual.HostNetwork != wanted.HostNetwork || actual.HostPID != wanted.HostPID || actual.HostIPC != wanted.HostIPC ||
		len(actual.InitContainers) != len(wanted.InitContainers) || len(actual.Volumes) != len(wanted.Volumes) ||
		len(actual.Containers) != len(wanted.Containers) {
		return true
	}
	for index := range wanted.Containers {
		if containerAdded(&actual.Containers[index], &wanted.Containers[index]) {
			return true
		}
	}
	return false
}

// containerAdded は、コンテナに、手で足された項目(環境変数、コマンド、ポート、マウント、特権)があるかを返す。
func containerAdded(have, want *corev1.Container) bool {
	if probesDiffer(have.ReadinessProbe, want.ReadinessProbe) || probesDiffer(have.LivenessProbe, want.LivenessProbe) || have.StartupProbe != nil {
		return true
	}
	if len(have.Env) != len(want.Env) || len(have.Command) != len(want.Command) || len(have.Args) != len(want.Args) ||
		len(have.Ports) != len(want.Ports) || len(have.VolumeMounts) != len(want.VolumeMounts) {
		return true
	}
	return have.SecurityContext != nil && have.SecurityContext.Privileged != nil && *have.SecurityContext.Privileged
}

// pointerDiffers は、2つのポインターの指す値が違うか(片方だけ nil も違い)を返す。
func pointerDiffers[Value comparable](actual, wanted *Value) bool {
	if actual == nil || wanted == nil {
		return actual != wanted
	}
	return *actual != *wanted
}

// actualReplicas は、Deployment の replicas の今の値を返す(kubectl scale で変えられていても気づくため)。
func actualReplicas(deployment *appsv1.Deployment) int {
	if deployment.Spec.Replicas == nil {
		return 1 // Kubernetes の既定値
	}
	return int(*deployment.Spec.Replicas)
}
