package cluster

import (
	"errors"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/workload/model"
)

// TestClient_ObserveJob は、Job の条件と、終わった Pod の終了コードを読むこと、持ち主の違うものは失敗にすることを確かめる。
func TestClient_ObserveJob(test *testing.T) {
	job := model.Job{ID: "0190a1b2-0000-7000-8000-0000000000aa", TenantID: "0190a1b2-0000-7000-8000-0000000000bb", Name: "migrate"}
	labels := map[string]string{sharedmodel.LabelManagedBy: sharedmodel.ManagedByValue, sharedmodel.LabelWorkloadID: job.ID.String()}
	kubeJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: job.Name, Namespace: job.Namespace(), Labels: labels},
		Spec:       batchv1.JobSpec{Suspend: ptr.To(false)},
		Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{
			{Type: batchv1.JobFailureTarget, Status: corev1.ConditionFalse},
			{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: batchv1.JobReasonDeadlineExceeded},
		}},
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "migrate-x", Namespace: job.Namespace(), Labels: labels},
		Status: corev1.PodStatus{Phase: corev1.PodFailed, ContainerStatuses: []corev1.ContainerStatus{
			{Name: "app", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 7, Reason: "Error"}}},
		}},
	}
	client, _ := newTestClient(kubeJob, pod)
	observation, err := client.ObserveJob(test.Context(), job)
	if err != nil || !observation.Found || observation.Suspended || !observation.Failed || !observation.DeadlineExceeded || observation.Complete {
		test.Fatalf("時間切れで失敗のはずが %+v、%v でした", observation, err)
	}
	if len(observation.Instances) != 1 || *observation.Instances[0].ExitCode != 7 {
		test.Fatalf("終了コード 7 の Pod のはずが %+v でした", observation.Instances)
	}

	kubeJob.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
	client, _ = newTestClient(kubeJob)
	if observation, err = client.ObserveJob(test.Context(), job); err != nil || !observation.Complete {
		test.Errorf("成功のはずが %+v、%v でした", observation, err)
	}
	client, _ = newTestClient()
	if observation, err = client.ObserveJob(test.Context(), job); err != nil || observation.Found {
		test.Errorf("無いはずが %+v、%v でした", observation, err)
	}
	kubeJob.Labels = nil
	client, _ = newTestClient(kubeJob)
	if _, err = client.ObserveJob(test.Context(), job); !errors.Is(err, ErrNotOwned) {
		test.Errorf("ErrNotOwned のはずが %v でした", err)
	}
}
