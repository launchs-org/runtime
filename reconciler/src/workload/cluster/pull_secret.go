package cluster

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/launchs-org/reconciler/workload/model"
)

// dockerHubAuthKey は、dockerconfigjson で Docker Hub を指すキー。kubelet は、docker.io のイメージの認証を、このキーで探す。
const dockerHubAuthKey = "https://index.docker.io/v1/"

// pullSecretName は、版ごとのイメージの認証の Secret の名前。利用者の秘密の値の Secret とは、型が違うので分ける。
func pullSecretName(config string) string { return config + "-pull" }

// registryAuthKey は、digest に固定したイメージ(host/repository@digest)のレジストリを、dockerconfigjson のキーにする。
func registryAuthKey(image string) string {
	host, _, _ := strings.Cut(image, "/")
	if host == "docker.io" || host == "index.docker.io" {
		return dockerHubAuthKey
	}
	return host
}

// dockerAuthEntry は、dockerconfigjson の、1つのレジストリの認証情報。
type dockerAuthEntry struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Auth     string `json:"auth"` // username:password の base64
}

// pullSecretManifest は、今の版のイメージの認証の Secret を組み立てる。指定が無ければ nil。復号した後の workload で呼ぶ。
func pullSecretManifest(workload model.Workload, owner metav1.Object) (*corev1.Secret, error) {
	auth := workload.Spec.PullAuth
	if auth == nil {
		return nil, nil
	}
	password := auth.Password.Reveal()
	// secret.Value は JSON にすると伏せられるので、ここで明示して取り出した文字列を入れる
	//nolint:gosec // dockerconfigjson の決まった形で password を入れる。Secret の中身にだけ使う
	encoded, err := json.Marshal(map[string]map[string]dockerAuthEntry{"auths": {registryAuthKey(workload.Spec.ImageDigest): {
		Username: auth.Username, Password: password, Auth: base64.StdEncoding.EncodeToString([]byte(auth.Username + ":" + password)),
	}}})
	if err != nil {
		return nil, fmt.Errorf("イメージの認証の組み立て: %w", err)
	}
	return &corev1.Secret{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: metav1.ObjectMeta{
			Name: pullSecretName(configName(workload, owner)), Namespace: workload.Namespace(),
			Labels: versionLabels(workload), OwnerReferences: []metav1.OwnerReference{ownerReference(owner)},
		},
		Immutable: ptr.To(true), Type: corev1.SecretTypeDockerConfigJson,
		Data: map[string][]byte{corev1.DockerConfigJsonKey: encoded},
	}, nil
}

// addImagePullAuth は、image_pull_auth のある版の Pod に、認証の Secret を指定する。指定が無ければ何も変えない
// (今動いている Pod を作り直さないため)。
// いつも取り直すのは、取り直すたびに、鍵が使えることを確かめるため。
// 鍵の無い Pod がノードに残ったイメージを使うことは、これでは防げない。防ぐのは Kubernetes 1.35 以降の KubeletEnsureSecretPulledImages。
func addImagePullAuth(pod *corev1.PodSpec, workload model.Workload, config string) {
	if workload.Spec.PullAuth == nil {
		return
	}
	pod.ImagePullSecrets = []corev1.LocalObjectReference{{Name: pullSecretName(config)}}
	pod.Containers[0].ImagePullPolicy = corev1.PullAlways
}
