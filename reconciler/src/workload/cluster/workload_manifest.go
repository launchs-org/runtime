package cluster

import (
	"fmt"
	"strconv"
	"strings"

	basemanifest "github.com/launchs-org/reconciler/base/manifest"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// containerName は、Pod の中のコンテナの名前。Workload に1つだけなので固定にする。
const containerName = "app"

// configVolumeName と secretVolumeName は、ファイルをマウントするための、Pod のボリュームの名前。
const (
	configVolumeName = "config"
	secretVolumeName = "secret"
)

// workloadLabels は、Workload のものに付けるラベル(dev-docs/database.md のラベルの表)。
func workloadLabels(ref model.WorkloadRef) map[string]string {
	return map[string]string{
		sharedmodel.LabelManagedBy:  sharedmodel.ManagedByValue,
		sharedmodel.LabelTenantID:   ref.TenantID.String(),
		sharedmodel.LabelWorkloadID: ref.ID.String(),
	}
}

// envKey は、env の ConfigMap と Secret のキー。
// env の name には、キーに使えない文字があるので、並び順の番号にする。
func envKey(index int) string { return fmt.Sprintf("env-%d", index) }

// fileKey は、files の ConfigMap と Secret のキー。
// path には、キーに使えない文字(/ など)があるので、並び順の番号にする。
func fileKey(index int) string { return fmt.Sprintf("file-%d", index) }

// deploymentManifest は Workload の Deployment を組み立てる。replicas は呼ぶ側が決める。
//
// 新しく作るときは replicas を 0 にし、ハッシュの注釈も付けずに作る(dev-docs/rbac.md の「作る順番」)。
// ConfigMap と Secret ができる前に Pod が起動して、CreateContainerConfigError になるのを防ぐため。
// selector は後から変えられないので、launchs.org/workload-id だけにする。
func deploymentManifest(workload model.Workload, runtimeClass string, replicas int, config string) *appsv1.Deployment {
	count := int32(replicas)
	// 準備ができてから 10 秒たつまで、準備できたとみなさない。起動直後だけ動いてすぐ落ちる版を、成功と誤判定しないため
	minReady := int32(10)
	revisionHistory := int32(0)
	ref := workload.Ref()
	// 専有の Volume を使うときは、古い Pod を止めてから起動する。指定しなければ Kubernetes の既定(ローリング更新)
	var strategy appsv1.DeploymentStrategy
	if workload.UsesDedicatedVolume() {
		strategy.Type = appsv1.RecreateDeploymentStrategyType
	}
	podLabels := workloadLabels(ref)
	podLabels[sharedmodel.LabelSpecVersion] = fmt.Sprint(workload.Spec.Version)
	manifest := &appsv1.Deployment{
		TypeMeta:   metav1.TypeMeta{APIVersion: "apps/v1", Kind: "Deployment"},
		ObjectMeta: metav1.ObjectMeta{Name: workload.Name, Namespace: workload.Namespace(), Labels: workloadLabels(ref)},
		Spec: appsv1.DeploymentSpec{
			Replicas:        &count,
			Strategy:        strategy,
			MinReadySeconds: minReady,
			// 巻き戻しは DB の版で行い、Kubernetes の履歴は使わない。古い ReplicaSet を残さないため
			RevisionHistoryLimit: &revisionHistory,
			Selector:             &metav1.LabelSelector{MatchLabels: map[string]string{sharedmodel.LabelWorkloadID: ref.ID.String()}},
			Template: corev1.PodTemplateSpec{
				// 再起動を指示した回数を注釈に書く。回数が変わるとひな形が変わり、ローリング更新で順に入れ替わる(kubectl rollout restart と同じ仕組み)。
				// watcher は、この注釈が DB の値と同じ Pod だけを、入れ替わったとみなす
				ObjectMeta: metav1.ObjectMeta{Labels: podLabels, Annotations: map[string]string{sharedmodel.AnnotationRestartGeneration: strconv.Itoa(workload.RestartGeneration)}},
				Spec:       podSpec(workload, runtimeClass, config),
			},
		},
	}
	addAPIAccess(&manifest.Spec.Template, workload, config)
	return manifest
}

// contentHash は、Deployment の中身(台数を除く)の manifest のハッシュを返す。
// 台数を入れないのは、台数だけを変える回(特に減らす回や 0 台にする回)を、新しい中身を作る回と区別するため。
// 台数の違いは、ハッシュではなく replicas そのものを比べて見つける。
func contentHash(workload model.Workload, runtimeClass, config string) (string, error) {
	return basemanifest.Hash(deploymentManifest(workload, runtimeClass, 0, config))
}

// podSpec は Pod のひな形の中身を組み立てる。
func podSpec(workload model.Workload, runtimeClass, config string) corev1.PodSpec {
	spec := workload.Spec
	grace := int64(spec.StopGraceSeconds)
	disabled := false
	pod := corev1.PodSpec{
		// 利用者のコンテナには、Kubernetes の API を呼べる ServiceAccount のトークンを渡さない
		AutomountServiceAccountToken: &disabled,
		// 他の Workload の Service の情報が、環境変数に混ざらないようにする
		EnableServiceLinks:            &disabled,
		TerminationGracePeriodSeconds: &grace,
		SecurityContext:               &corev1.PodSecurityContext{SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}},
		Containers:                    []corev1.Container{container(workload, config)},
	}
	if runtimeClass != "" {
		pod.RuntimeClassName = &runtimeClass
	}
	addImagePullAuth(&pod, workload, config)
	pod.Volumes, pod.Containers[0].VolumeMounts = fileVolumes(workload, config)
	claimVolumes, claimMounts := persistentVolumes(workload)
	if len(claimVolumes) > 0 {
		// root でないイメージも Volume に書けるようにする(新しいディスクは root の持ち物なので、グループで書けるようにする)
		pod.SecurityContext.FSGroup = ptr.To(volumeGroup)
		pod.SecurityContext.FSGroupChangePolicy = ptr.To(corev1.FSGroupChangeOnRootMismatch)
	}
	pod.Volumes = append(pod.Volumes, claimVolumes...)
	pod.Containers[0].VolumeMounts = append(pod.Containers[0].VolumeMounts, claimMounts...)
	return pod
}

// container は利用者のコンテナを組み立てる。
// メモリと一時的なディスクは確保量と上限を同じにする。CPU は確保量だけで、上限は付けない(dev-docs/concepts.md)。
func container(workload model.Workload, config string) corev1.Container {
	spec := workload.Spec
	mebibytes := func(value int) resource.Quantity { return *resource.NewQuantity(int64(value)<<20, resource.BinarySI) }
	memory, storage := mebibytes(spec.MemoryMiB), mebibytes(spec.EphemeralStorageMiB)
	built := corev1.Container{
		Name: containerName, Image: spec.ImageDigest,
		Command: escapeDollars(spec.Command), Args: escapeDollars(spec.Args),
		Env: envVars(workload, config),
		// 確認は、省いたときの readiness も含めて model が決めている。liveness を省けば確かめない
		ReadinessProbe: probeManifest(spec.Readiness), LivenessProbe: probeManifest(spec.Liveness),
		// NET_RAW を外す。baseline の既定では付いていて、他の Pod になりすました通信(ARP や ICMP のなりすまし)に使えるため
		SecurityContext: &corev1.SecurityContext{Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"NET_RAW"}}},
		Resources: corev1.ResourceRequirements{
			Requests: corev1.ResourceList{
				corev1.ResourceCPU:              *resource.NewMilliQuantity(int64(spec.CPUMillis), resource.DecimalSI),
				corev1.ResourceMemory:           memory,
				corev1.ResourceEphemeralStorage: storage,
			},
			Limits: corev1.ResourceList{corev1.ResourceMemory: memory, corev1.ResourceEphemeralStorage: storage},
		},
	}
	for _, port := range spec.Ports {
		built.Ports = append(built.Ports, corev1.ContainerPort{Name: portName(port.Protocol, port.Number), ContainerPort: int32(port.Number), Protocol: transport(port.Protocol)})
	}
	return built
}

// portName は、通信の種類(t か u)と番号から作るポートの名前(`t80`、`u53`)を返す。
// コンテナのポート名、Service のポート名、targetPort の名前に使う。
// 名前は 15 文字までで、Workload のポート名(63 文字まで)が入らず、番号だけだと、番号を変えるデプロイの間に旧い Instance へ届かなくなる。
// 通信の種類と番号は、同じ Workload の中で重ならない(同じ番号の TCP が2つ入ることは無い)ので、名前もぶつからない。
// http は TCP の上で動くので t。Kubernetes は、Pod ごとに、名前と protocol が合うコンテナのポートへ通信を流す。
func portName(protocol sharedmodel.Protocol, number int) string {
	return portNameOf(transport(protocol), number)
}

// portNameOf は、Kubernetes の通信の種類と番号から、ポートの名前を返す(UDP は u、それ以外は t)。
func portNameOf(protocol corev1.Protocol, number int) string {
	if protocol == corev1.ProtocolUDP {
		return fmt.Sprintf("u%d", number)
	}
	return fmt.Sprintf("t%d", number)
}

// transport は、実行基盤のプロトコルを、Kubernetes のものにする。http は TCP の上で動く。
func transport(protocol sharedmodel.Protocol) corev1.Protocol {
	if protocol.Transport() == "udp" {
		return corev1.ProtocolUDP
	}
	return corev1.ProtocolTCP
}

// escapeDollars は、command と args の $ を $$ にする。
// Kubernetes は $(NAME) を環境変数の値に置き換えるので、送られた文字列をそのままコンテナに渡すため。
func escapeDollars(values []string) []string {
	if values == nil {
		return nil
	}
	escaped := make([]string, len(values))
	for index, value := range values {
		escaped[index] = strings.ReplaceAll(value, "$", "$$")
	}
	return escaped
}

// envVars は環境変数を、送られた並び順のまま組み立てる。
// 値は必ず ConfigMap か Secret の参照にする。Deployment に直接書くと、秘密の値が Deployment を読める人に見えてしまい、
// 値の中の $(NAME) も展開されるため。
func envVars(workload model.Workload, config string) []corev1.EnvVar {
	var vars []corev1.EnvVar
	for index, item := range workload.Spec.Env {
		reference := corev1.LocalObjectReference{Name: config}
		source := corev1.EnvVarSource{}
		if item.Secret {
			source.SecretKeyRef = &corev1.SecretKeySelector{LocalObjectReference: reference, Key: envKey(index)}
		} else {
			source.ConfigMapKeyRef = &corev1.ConfigMapKeySelector{LocalObjectReference: reference, Key: envKey(index)}
		}
		vars = append(vars, corev1.EnvVar{Name: item.Name, ValueFrom: &source})
	}
	return vars
}

// fileVolumes は、files を、subPath で読み取り専用にマウントする設定を返す。
// 秘密でないファイルは ConfigMap から、秘密のファイルは Secret から。キーの番号は、files の並び順。
func fileVolumes(workload model.Workload, config string) ([]corev1.Volume, []corev1.VolumeMount) {
	var configItems, secretItems []corev1.KeyToPath
	var mounts []corev1.VolumeMount
	for index, item := range workload.Spec.Files {
		volume := configVolumeName
		keyItem := corev1.KeyToPath{Key: fileKey(index), Path: fileKey(index)}
		if item.Secret {
			volume = secretVolumeName
			secretItems = append(secretItems, keyItem)
		} else {
			configItems = append(configItems, keyItem)
		}
		mounts = append(mounts, corev1.VolumeMount{Name: volume, MountPath: item.Path, SubPath: fileKey(index), ReadOnly: true})
	}
	var volumes []corev1.Volume
	if len(configItems) > 0 {
		volumes = append(volumes, corev1.Volume{Name: configVolumeName, VolumeSource: corev1.VolumeSource{
			ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: config}, Items: configItems},
		}})
	}
	if len(secretItems) > 0 {
		volumes = append(volumes, corev1.Volume{Name: secretVolumeName, VolumeSource: corev1.VolumeSource{
			Secret: &corev1.SecretVolumeSource{SecretName: config, Items: secretItems},
		}})
	}
	return volumes, mounts
}
