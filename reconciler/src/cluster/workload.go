package cluster

import (
	"context"
	"errors"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/launchs-org/reconciler/model"
)

// ErrNotOwned は、同じ名前のものがあるが、この Workload のものではない(managed-by か workload-id が違う)ことを表す。
// 他のものを、黙って自分のものにも、消しもしないための安全網。
var ErrNotOwned = errors.New("この Workload のものではありません")

// ErrWorkloadTerminating は、Deployment を消している途中で、まだ作り直せないことを表す。消え終わったら次の回で作る。
var ErrWorkloadTerminating = errors.New("Deployment を消している途中です")

// ErrDeploymentChanged は、反映を決めた後で、Deployment が別のものに替わったか、他から変えられたことを表す。
// 古い判断で置き換えないため、この回はやめて、次の回で読み直してやり直す。
var ErrDeploymentChanged = errors.New("Deployment が判断の後で変わりました")

// deploymentIdentity は、反映を決めたときに見た Deployment の、作り直しと変更を見分ける値。
type deploymentIdentity struct {
	uid        types.UID
	generation int64
}

// identityOf は、Deployment の UID と世代を返す。
func identityOf(deployment *appsv1.Deployment) deploymentIdentity {
	return deploymentIdentity{uid: deployment.UID, generation: deployment.Generation}
}

// ApplyWorkload は、Workload の Deployment、ConfigMap、Secret、Service を、あるべき姿にそろえる。
//
// 作る順番(dev-docs/rbac.md):
//  1. Deployment を replicas 0、中身は最小で作る(持ち主の UID を得るため。Pod はまだ起動しない)
//  2. その UID を持ち主にして ConfigMap と Secret を作る(秘密の値は、ここで初めて復号する)
//  3. Service を作る
//  4. Deployment を、あるべき姿(replicas は count、ハッシュ付き)に置き換える
//
// 途中で落ちても、ハッシュの注釈が無いので、次の回は 2 から続けられる。違いが無く、台数もそろっていれば、読むだけで何も書かない。
// 台数がそろうまでは、ConfigMap と Secret を毎回作ろうとする(消されても戻すため。作ってあれば AlreadyExists で続ける)。
func (client *Client) ApplyWorkload(ctx context.Context, workload model.Workload, open model.Opener, stillWanted model.CreateGuard) error {
	api := client.Clientset().AppsV1().Deployments(workload.Namespace())
	existing, err := api.Get(ctx, workload.Name, metav1.GetOptions{})
	switch {
	case apierrors.IsNotFound(err):
		existing, err = client.createDeployment(ctx, workload, stillWanted)
		if err != nil || existing == nil {
			return err
		}
	case err != nil:
		return fmt.Errorf("Deployment の取得: %w", err)
	default:
		if err := checkOwner(existing, workload.Ref()); err != nil {
			return err
		}
	}
	decided := identityOf(existing)
	config := configName(workload, existing)
	hash, err := contentHash(workload, client.runtimeClass, config)
	if err != nil {
		return err
	}
	desired := deploymentManifest(workload, client.runtimeClass, workload.Count, config)
	drift := detectDrift(existing, desired, hash)
	short := int(existing.Status.AvailableReplicas) < workload.Count
	// 0 台にするときは、ConfigMap と Secret が要らないので作らない(復号に失敗しても、止められるようにするため)
	var configErr error
	if workload.Count > 0 && (drift.hashChanged || short) {
		configErr = client.createConfig(ctx, workload, open, existing)
	}
	// 新しい中身(ハッシュが変わった)の ConfigMap と Secret が無いまま、置き換えない。
	// ハッシュが同じなら、作り直しを試しただけ(その版のものは作ってあるはず)なので、失敗しても、
	// 台数や手で変えられた項目の反映は続ける。失敗は最後に返す
	if configErr != nil && drift.hashChanged {
		return configErr
	}
	// Service の失敗(他のものと名前がぶつかるなど)では、Deployment を置き換えない(今までどおり)
	if err := client.ensureService(ctx, workload, existing); err != nil {
		return errors.Join(configErr, err)
	}
	if !drift.changed {
		return configErr
	}
	desired.ObjectMeta = withHash(desired.ObjectMeta, hash)
	return errors.Join(configErr, client.replaceDeployment(ctx, workload.Ref(), decided, desired))
}

// checkOwner は、Deployment がこの Workload のもので、消している途中でないことを確かめる。
func checkOwner(deployment *appsv1.Deployment, ref model.WorkloadRef) error {
	if !ref.ID.OwnedBy(deployment.Labels) {
		return fmt.Errorf("Deployment %s: %w", ref.Name, ErrNotOwned)
	}
	if deployment.DeletionTimestamp != nil {
		return fmt.Errorf("Deployment %s: %w", ref.Name, ErrWorkloadTerminating)
	}
	return nil
}
