package cluster

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/launchs-org/reconciler/base/rule"

	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/launchs-org/reconciler/workload/model"
)

// jobConfigName は、job の ConfigMap と Secret の名前。
func jobConfigName(workload model.Workload) string {
	return fmt.Sprintf("%s-v%d-job-%s", workload.Name, workload.Spec.Version, workload.Spec.Fingerprint)
}

// jobManifest は、job の Workload の Job を組み立てる。いつも止めた状態(suspend)で作り、用意ができてから動かす。
//
// やり直しごとに新しい Pod にする(restartPolicy: Never)。前の回のログと終了コードが残るようにするため。
// timeout_seconds は、やり直し全部の合計の上限(activeDeadlineSeconds)。
func jobManifest(workload model.Workload, runtimeClass string) *batchv1.Job {
	ref := workload.Ref()
	// Pod のひな形は、Deployment と同じ(隔離、トークンを渡さない、env と files の渡し方)。違うのはやり直しの扱いだけ
	template := deploymentManifest(workload, runtimeClass, 0, jobConfigName(workload)).Spec.Template
	template.Annotations = nil
	template.Spec.RestartPolicy = "Never"
	applyProfile(&template.Spec, workload.Spec.Profile)
	return &batchv1.Job{
		TypeMeta:   metav1.TypeMeta{APIVersion: "batch/v1", Kind: "Job"},
		ObjectMeta: metav1.ObjectMeta{Name: workload.Name, Namespace: workload.Namespace(), Labels: workloadLabels(ref)},
		Spec: batchv1.JobSpec{
			Suspend:               ptr.To(true),
			Completions:           ptr.To(int32(1)),
			Parallelism:           ptr.To(int32(1)),
			BackoffLimit:          ptr.To(int32(workload.Spec.Retries)),
			ActiveDeadlineSeconds: ptr.To(jobDeadline(workload)),
			Template:              template,
		},
	}
}

// jobDeadline は、Job の実行時間の上限(秒)。パイプラインの step は、全体の残り時間の方が短ければ、それにする
// (全体の制限時間で、動いている step が Kubernetes に止められるようにするため)。
func jobDeadline(workload model.Workload) int64 {
	if workload.MaxRunSeconds > 0 {
		return int64(min(workload.Spec.TimeoutSeconds, workload.MaxRunSeconds))
	}
	return int64(workload.Spec.TimeoutSeconds)
}

// ApplyJob は、job を実行させる。順番は次のとおりで、途中で落ちても、次の回に続きから行く。
//
//  1. 行がまだあることを確かめて、Job を止めた状態で作る
//  2. その UID を持ち主にして ConfigMap と Secret を作り直す
//  3. guards.Start で、実行を始めたことを DB に残す(始めてはいけなければ、Job を消す)
//  4. Job を動かす(suspend を外す)
//
// started(DB に始めた記録がある)のに Job が無ければ、作り直さない。同じ処理をもう一度動かさないため
// (watcher が failed にする)。動き出した Job には触らない。
func (client *Client) ApplyJob(ctx context.Context, workload model.Workload, started bool, open model.Opener, guards model.JobGuards) error {
	api := client.Clientset().BatchV1().Jobs(workload.Namespace())
	existing, err := api.Get(ctx, workload.Name, metav1.GetOptions{})
	switch {
	case apierrors.IsNotFound(err) && started:
		return nil
	case apierrors.IsNotFound(err):
		existing, err = client.createJob(ctx, workload, guards.Wanted)
		if err != nil || existing == nil {
			return err
		}
	case err != nil:
		return fmt.Errorf("Job の取得: %w", err)
	}
	if err := checkJobOwner(existing, workload.Ref()); err != nil {
		return err
	}
	if !ptr.Deref(existing.Spec.Suspend, false) {
		return nil
	}
	// 消された Job の持ち物の ConfigMap と Secret が同じ名前で残っていると、「作ってある」と取り違えた後で消される。
	// 読む権限が無いので、まだ動かしていない間に、消して作り直す
	if err := client.deleteConfig(ctx, workload); err != nil {
		return err
	}
	if err := client.createConfig(ctx, workload, open, existing); err != nil {
		return err
	}
	wanted, err := guards.Start(ctx)
	if err != nil {
		return fmt.Errorf("始めた記録: %w", err)
	}
	if !wanted {
		// 行が消えていると、この後は誰も消さないので、ここで消す
		slog.InfoContext(ctx, "行が消えたか削除中なので、job を始めずに消します", "workload_id", workload.ID.String())
		_, err := client.DeleteJob(ctx, workload.Ref())
		return err
	}
	return client.resumeJob(ctx, workload.Ref(), existing)
}

// createJob は、行がまだあることを確かめて、Job を止めた状態で作る。作ってはいけないなら nil(失敗ではない)。
func (client *Client) createJob(ctx context.Context, workload model.Workload, stillWanted rule.CreateGuard) (*batchv1.Job, error) {
	wanted, err := stillWanted(ctx)
	if err != nil {
		return nil, fmt.Errorf("作る前の確認: %w", err)
	}
	if !wanted {
		slog.InfoContext(ctx, "行が消えたか削除中なので、Job を作りません", "workload_id", workload.ID.String())
		return nil, nil
	}
	created, err := client.Clientset().BatchV1().Jobs(workload.Namespace()).Create(ctx, jobManifest(workload, client.runtimeClass), metav1.CreateOptions{})
	if err != nil {
		return nil, fmt.Errorf("Job の作成: %w", err)
	}
	slog.InfoContext(ctx, "Job を作りました", "workload_id", workload.ID.String(), "tenant_id", workload.TenantID.String())
	return created, nil
}

// deleteConfig は、job の ConfigMap と Secret(API の鍵のものも)を名前で消す。無ければ何もしない。
func (client *Client) deleteConfig(ctx context.Context, workload model.Workload) error {
	namespace, name := workload.Namespace(), jobConfigName(workload)
	if err := client.deleteConfigNamed(ctx, namespace, name); err != nil {
		return err
	}
	if workload.Spec.APIKey == nil {
		return nil
	}
	return client.deleteSecret(ctx, namespace, apiKeySecretName(name, workload.Spec.APIKey))
}

// resumeJob は、止めてある Job を動かす。作った直後は controller が status を書き換えるので、読み直してから置き換える。
// 読み直したものが別の Job(UID が違う)なら、ConfigMap の持ち主が合わないので、この回はやめる。
func (client *Client) resumeJob(ctx context.Context, ref model.WorkloadRef, decided *batchv1.Job) error {
	api := client.Clientset().BatchV1().Jobs(ref.Namespace())
	current, err := api.Get(ctx, ref.Name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("Job の取得: %w", err)
	}
	if current.UID != decided.UID {
		return fmt.Errorf("Job %s: %w", ref.Name, ErrDeploymentChanged)
	}
	current.Spec.Suspend = ptr.To(false)
	if _, err := api.Update(ctx, current, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("Job を動かす: %w", err)
	}
	slog.InfoContext(ctx, "job を始めました", "workload_id", ref.ID.String(), "tenant_id", ref.TenantID.String())
	return nil
}

// checkJobOwner は、Job がこの Workload のもので、消している途中でないことを確かめる。
func checkJobOwner(job *batchv1.Job, ref model.WorkloadRef) error {
	if !ref.ID.OwnedBy(job.Labels) {
		return fmt.Errorf("Job %s: %w", ref.Name, ErrNotOwned)
	}
	if job.DeletionTimestamp != nil {
		return fmt.Errorf("Job %s: %w", ref.Name, ErrWorkloadTerminating)
	}
	return nil
}

// DeleteJob は、Job を Foreground で消す。Pod、ConfigMap、Secret は持ち主が消えると一緒に消える。
// もう無ければ true。この Workload のものでなければ触らない。
func (client *Client) DeleteJob(ctx context.Context, ref model.WorkloadRef) (bool, error) {
	api := client.Clientset().BatchV1().Jobs(ref.Namespace())
	existing, err := api.Get(ctx, ref.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("Job の取得: %w", err)
	}
	if !ref.ID.OwnedBy(existing.Labels) {
		return false, fmt.Errorf("Job %s: %w", ref.Name, ErrNotOwned)
	}
	if existing.DeletionTimestamp != nil {
		return false, nil
	}
	policy := metav1.DeletePropagationForeground
	options := metav1.DeleteOptions{PropagationPolicy: &policy, Preconditions: &metav1.Preconditions{UID: &existing.UID}}
	if err := api.Delete(ctx, ref.Name, options); err != nil && !apierrors.IsNotFound(err) {
		return false, fmt.Errorf("Job の削除: %w", err)
	}
	slog.InfoContext(ctx, "Job の削除を指示しました", "workload_id", ref.ID.String(), "tenant_id", ref.TenantID.String())
	return false, nil
}
