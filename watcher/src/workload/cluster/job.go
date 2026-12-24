package cluster

import (
	"context"
	"fmt"

	podbase "github.com/launchs-org/watcher/base/pod"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/watcher/workload/model"
)

// ObserveJob は、job の Job と Pod を読んで、様子を返す(読むだけ)。
// 終わった Pod も読む(終了コードと失敗の理由を知るため)。やり直しは 10 回までなので、数は限られる。
func (client *Client) ObserveJob(ctx context.Context, job model.Job) (model.JobObservation, error) {
	var observation model.JobObservation
	found, err := client.Clientset().BatchV1().Jobs(job.Namespace()).Get(ctx, job.Name, metav1.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return observation, fmt.Errorf("Job の取得: %w", err)
	}
	if err == nil {
		// 持ち主の違うものは、無いものとせず失敗にする(long_running と同じ)
		if !job.ID.OwnedBy(found.Labels) {
			return observation, fmt.Errorf("Job %s: %w", job.Name, ErrNotOwned)
		}
		observation = jobObservation(found)
	}
	pods, err := podbase.List(ctx, client.Client, job.TenantID, job.ID, metav1.ListOptions{})
	if err != nil {
		return observation, err
	}
	for index := range pods {
		if job.ID.OwnedBy(pods[index].Labels) {
			observation.Instances = append(observation.Instances, podObservation(&pods[index]))
		}
	}
	return observation, nil
}

// jobObservation は、Job から、動かしているか、終わったかを取り出す。
func jobObservation(job *batchv1.Job) model.JobObservation {
	observation := model.JobObservation{Found: true, Suspended: job.Spec.Suspend != nil && *job.Spec.Suspend}
	for _, condition := range job.Status.Conditions {
		if condition.Status != corev1.ConditionTrue {
			continue
		}
		// 終わったかは Complete と Failed だけで分かる。ほかの条件(止めている、終わる途中)は見ない
		if condition.Type == batchv1.JobComplete {
			observation.Complete = true
		}
		if condition.Type == batchv1.JobFailed {
			observation.Failed = true
			observation.DeadlineExceeded = condition.Reason == batchv1.JobReasonDeadlineExceeded
		}
	}
	return observation
}
