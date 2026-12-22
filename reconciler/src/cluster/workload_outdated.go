package cluster

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// Outdated は、動いている Deployment が、今の作り方(manifest の組み立て方)と違うかを、注釈のハッシュで返す。
// Deployment が無いか、作っている途中(ハッシュが無い)なら false(普段の反映に任せる)。
func (client *Client) Outdated(ctx context.Context, workload model.Workload) (bool, error) {
	deployment, hash, err := client.currentAndHash(ctx, workload)
	if err != nil || deployment == nil {
		return false, err
	}
	recorded := deployment.Annotations[sharedmodel.AnnotationManifestHash]
	return recorded != "" && recorded != hash, nil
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
