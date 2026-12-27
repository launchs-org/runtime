package e2e

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// jobTimeout は、job が終わるのを待つ上限(イメージの取得と、やり直しの間隔を含む)。
const jobTimeout = 3 * time.Minute

// createJob は、sh のスクリプトを動かす job を作る。
func createJob(test *testing.T, tenantID, name, script string, specFields map[string]any) workload {
	test.Helper()
	specBody := map[string]any{"image": e2eImage, "command": []string{"sh"}, "args": []string{"-c", script}}
	for key, value := range specFields {
		specBody[key] = value
	}
	created := createWorkload(test, tenantID, map[string]any{"name": name, "type": "job", "spec": specBody})
	if created.Status != "running" || created.Count != nil {
		test.Fatalf("台数の無い running の job のはずが %s でした", summarize(created))
	}
	return created
}

// waitJob は、job が status で終わるのを待つ。
func waitJob(test *testing.T, id, status string) workload {
	test.Helper()
	finished := waitWorkload(test, id, "job が終わること", jobTimeout, func(current workload) bool {
		return current.Status == "succeeded" || current.Status == "failed"
	})
	if finished.Status != status || finished.FinishedAt == nil {
		test.Fatalf("%s のはずが %s でした", status, summarize(finished))
	}
	return finished
}

// waitJobCleaned は、Job と Pod が消えるのを待つ。
func waitJobCleaned(test *testing.T, tenantID string, target workload) {
	test.Helper()
	eventually(test, 2*time.Minute, "Job と Pod が消えること", func() (bool, string, error) {
		_, err := env.kube.BatchV1().Jobs("t-"+tenantID).Get(test.Context(), target.Name, metav1.GetOptions{})
		pods := len(podsOf(test, tenantID, target.ID))
		if err != nil && !apierrors.IsNotFound(err) {
			return false, "", err
		}
		return apierrors.IsNotFound(err) && pods == 0, strconv.Itoa(pods) + " 個の Pod", nil
	})
}

// TestJob_Succeeds は、env と秘密の値が届き、成功が記録され、後で Job と Pod が消えてもログが取れて、
// 終わった job が数の上限に数えられないことを確かめる。
func TestJob_Succeeds(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-job-ok", map[string]any{"workloads": 1})
	marker := randomHex(test, 6)
	created := createJob(test, tenantRow.ID, "migrate", `echo "GOT-$PLAIN-$TOKEN"`, map[string]any{"env": []map[string]any{
		{"name": "PLAIN", "value": "visible"}, {"name": "TOKEN", "value": marker, "secret": true},
	}})

	// 操作の 409 は、終わる前でも後でも同じ
	base := "/api/v1/workloads/" + created.ID
	for _, operation := range []request{
		{method: http.MethodPatch, path: base, body: map[string]any{"count": 1}},
		{method: http.MethodPost, path: base + "/specs", body: map[string]any{"image": e2eImage}},
		{method: http.MethodPost, path: base + "/rollback", body: map[string]any{"version": 1}},
		{method: http.MethodPost, path: base + "/restart"},
	} {
		expectError(test, send(test, operation), http.StatusConflict, "not_supported_for_job")
	}

	finished := waitJob(test, created.ID, "succeeded")
	if finished.ExitCode == nil || *finished.ExitCode != 0 || len(finished.Reasons) != 0 {
		test.Errorf("終了コード 0 で理由なしのはずが %s でした", summarize(finished))
	}
	// 上限 1 でも、終わった job は数えない
	createJob(test, tenantRow.ID, "again", "true", nil)
	waitJobCleaned(test, tenantRow.ID, created)
	eventually(test, logsTimeout, "消した後もログが取れること", func() (bool, string, error) {
		page := getLogs(test, base+"/logs", url.Values{})
		for _, item := range page.Items {
			if item.Message == "GOT-visible-"+marker {
				return true, "", nil
			}
		}
		return false, strconv.Itoa(len(page.Items)) + " 行", nil
	})
	if current := getWorkload(test, created.ID); current.Status != "succeeded" {
		test.Errorf("消した後も succeeded のはずが %s でした", summarize(current))
	}
}

// TestJob_Fails は、0 以外で終わる job が retries 回やり直してから failed になることを確かめる。
func TestJob_Fails(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-job-fail", nil)
	marker := randomHex(test, 6)
	created := createJob(test, tenantRow.ID, "broken", "echo TRY-"+marker+"; exit 3", map[string]any{"retries": 1})

	finished := waitJob(test, created.ID, "failed")
	if finished.ExitCode == nil || *finished.ExitCode != 3 || !hasReason(finished, "job_failed") {
		test.Errorf("終了コード 3 と job_failed のはずが %s でした", summarize(finished))
	}
	eventually(test, logsTimeout, "2 回分のログが取れること", func() (bool, string, error) {
		page := getLogs(test, "/api/v1/workloads/"+created.ID+"/logs", url.Values{})
		instances := map[string]bool{}
		for _, item := range page.Items {
			if strings.HasPrefix(item.Message, "TRY-") {
				instances[item.Instance] = true
			}
		}
		return len(instances) == 2, strconv.Itoa(len(instances)) + " Instance", nil
	})
}

// TestJob_TimeoutAndDelete は、時間の上限を超えた job が failed になることと、実行中の job を消せることを確かめる。
func TestJob_TimeoutAndDelete(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-job-timeout", nil)
	slow := createJob(test, tenantRow.ID, "slow", "sleep 3600", map[string]any{"timeout_seconds": 20})
	running := createJob(test, tenantRow.ID, "forever", "sleep 3600", nil)

	finished := waitJob(test, slow.ID, "failed")
	if !hasReason(finished, "job_timeout") {
		test.Errorf("job_timeout のはずが %s でした", summarize(finished))
	}

	waitWorkload(test, running.ID, "job が動くこと", jobTimeout, func(current workload) bool { return current.ReadyCount == 1 })
	deleteWorkload(test, running.ID)
	eventually(test, 2*time.Minute, "実行中の job が消えること", func() (bool, string, error) {
		response := send(test, request{method: http.MethodGet, path: "/api/v1/workloads/" + running.ID})
		return response.status == http.StatusNotFound, strconv.Itoa(response.status), nil
	})
	waitJobCleaned(test, tenantRow.ID, running)
}

// TestJob_Output は、job が終了メッセージに書いた文字列が、結果の output に入ることを確かめる。
func TestJob_Output(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-job-output", map[string]any{"workloads": 1})
	marker := "sha256:" + randomHex(test, 16)
	created := createJob(test, tenantRow.ID, "report", "printf '%s' "+marker+" > /dev/termination-log", nil)

	finished := waitJob(test, created.ID, "succeeded")
	if finished.Output == nil || *finished.Output != marker {
		test.Errorf("output が %s のはずが %v でした", marker, finished.Output)
	}
}
