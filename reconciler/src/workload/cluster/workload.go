package cluster

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	basemanifest "github.com/launchs-org/reconciler/base/manifest"
	"github.com/launchs-org/reconciler/base/rule"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/launchs-org/reconciler/workload/model"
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
// 入れ替えが終わるまでは、ConfigMap と Secret を毎回作ろうとする(消されても戻すため。作ってあれば AlreadyExists で続ける)。
func (client *Client) ApplyWorkload(ctx context.Context, workload model.Workload, open model.Opener, stillWanted rule.CreateGuard) error {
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
	plan := planServing(existing, hash)
	// 新しい中身(ハッシュが変わった)の ConfigMap と Secret が無いまま、置き換えない。失敗は最後に返す
	configErr, blocked := client.prepareConfig(ctx, workload, open, existing, configNeed{hashChanged: drift.hashChanged, midRollout: !plan.finished})
	if blocked {
		return configErr
	}
	// Service の失敗(他のものと名前がぶつかるなど)では、Deployment を置き換えない(今までどおり)
	if err := client.ensureService(ctx, workload, existing, plan); err != nil {
		return errors.Join(configErr, err)
	}
	if !drift.changed {
		if plan.annotate {
			return errors.Join(configErr, client.recordServing(ctx, workload.Ref(), existing, plan))
		}
		return configErr
	}
	if drift.hashChanged {
		keepExclusive(existing, desired)
	}
	desired.ObjectMeta = withServing(basemanifest.WithHash(desired.ObjectMeta, hash), plan)
	return errors.Join(configErr, client.replaceIfWanted(ctx, workload.Ref(), decided, desired, stillWanted))
}

// replaceIfWanted は、判断に使った行のままかを、置き換える直前にもう一度確かめてから、Deployment を置き換える。
// 巻き戻しなどで行が変わっていたら、捨てた版へ置き換えず、失敗にもせず、次の回に読み直してやり直す。
func (client *Client) replaceIfWanted(ctx context.Context, ref model.WorkloadRef, decided deploymentIdentity, desired *appsv1.Deployment, stillWanted rule.CreateGuard) error {
	wanted, err := stillWanted(ctx)
	if err != nil {
		return fmt.Errorf("置き換える前の確認: %w", err)
	}
	if !wanted {
		slog.InfoContext(ctx, "行が変わったか消えたので、Deployment を置き換えません", "workload_id", ref.ID.String())
		return nil
	}
	return client.replaceDeployment(ctx, ref, decided, desired)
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

// configNeed は、ConfigMap と Secret を作るかの判断に使う、Deployment の様子。
type configNeed struct {
	hashChanged bool // 中身(ハッシュ)が変わった
	midRollout  bool // 今の版の入れ替えが終わっていない
}

// prepareConfig は、この回に ConfigMap と Secret を作る必要があれば作り、その失敗で、置き換えを止めるか(blocked)を返す。
//
// 0 台にするときは、要らないので作らない(復号に失敗しても、止められるようにするため)。
// 入れ替えが終わるまでは、古い Pod が十分に動いていても、新しい版の設定が消えていれば作り直す
// (消えたままだと、新しい Pod が作れず、入れ替えが進まないため)。台数を増やすときも作る
// (0 台の間は作っていないので、増やす前に作らないと、設定の無い Pod が起動しようとして失敗するため)。
//
// 止めるのは、ハッシュが変わったときと、0 台から増やすとき(作れないまま置き換えると、設定の無い Pod ができるため)。
// ハッシュが同じで、すでに動いている台数の変更や手で変えられた項目の反映は、作り直しを試しただけなので、失敗しても続ける。
func (client *Client) prepareConfig(ctx context.Context, workload model.Workload, open model.Opener, existing *appsv1.Deployment, need configNeed) (configErr error, blocked bool) {
	running := actualReplicas(existing)
	scalingUp := workload.Count > running
	if workload.Count == 0 || (!need.hashChanged && !need.midRollout && !scalingUp) {
		return nil, false
	}
	configErr = client.createConfig(ctx, workload, open, existing)
	return configErr, configErr != nil && (need.hashChanged || (scalingUp && running == 0))
}
