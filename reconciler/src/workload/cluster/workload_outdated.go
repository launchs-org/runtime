package cluster

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// rolloutCompleteReason は、入れ替えが終わった Deployment の、条件 Progressing の理由(Kubernetes の決まった文字列)。
const rolloutCompleteReason = "NewReplicaSetAvailable"

// Outdated は、動いている Deployment が、今の作り方(manifest の組み立て方)と違うかを、注釈のハッシュで返す。
// ハッシュが同じでも、入れ替えの途中なら true にする。途中で止めた移行をやり直したときに、前の回の続きを待たずに
// 次を置き換えると、同時に入れ替わる数が上限を超えるため。
// Deployment が無いか、作っている途中(ハッシュが無い)なら false(普段の反映に任せる)。
func (client *Client) Outdated(ctx context.Context, workload model.Workload) (bool, error) {
	deployment, hash, err := client.currentAndHash(ctx, workload)
	if err != nil || deployment == nil {
		return false, err
	}
	recorded := deployment.Annotations[sharedmodel.AnnotationManifestHash]
	return recorded != "" && (recorded != hash || replacing(deployment)), nil
}

// replacing は、Pod の入れ替えが、まだ一度も終わっていないかを返す。
// 使える数では見ない。入れ替えの後に Pod が落ちているだけのものまで待つと、起動が遅れるため。
// 終わったことは、Deployment の controller が条件 Progressing の理由に残し、後で Pod が落ちても変わらない。
func replacing(deployment *appsv1.Deployment) bool {
	if deployment.Status.ObservedGeneration < deployment.Generation {
		return true
	}
	for _, condition := range deployment.Status.Conditions {
		if condition.Type == appsv1.DeploymentProgressing {
			return condition.Reason != rolloutCompleteReason
		}
	}
	return false
}

// RolledOut は、今の作り方のものへの入れ替えが終わったかを返す。
func (client *Client) RolledOut(ctx context.Context, workload model.Workload) (bool, error) {
	deployment, hash, err := client.currentAndHash(ctx, workload)
	if err != nil || deployment == nil {
		return false, err
	}
	return rolloutFinished(deployment, hash), nil
}

// currentAndHash は、今の Deployment(無ければ nil)と、今の作り方でのハッシュを返す。
func (client *Client) currentAndHash(ctx context.Context, workload model.Workload) (*appsv1.Deployment, string, error) {
	deployment, err := client.Clientset().AppsV1().Deployments(workload.Namespace()).Get(ctx, workload.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("Deployment の取得: %w", err)
	}
	if err := checkOwner(deployment, workload.Ref()); err != nil {
		return nil, "", err
	}
	hash, err := contentHash(workload, client.runtimeClass, configName(workload, deployment))
	return deployment, hash, err
}
