package e2e

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// pipelineTimeout は、パイプラインが終わるのを待つ上限(step ごとのイメージの取得と Volume の用意を含む)。
const pipelineTimeout = 5 * time.Minute

// pipeline は、API のパイプライン。
type pipeline struct {
	ID         string         `json:"id"`
	Status     string         `json:"status"`
	Reason     *string        `json:"reason"`
	FinishedAt *string        `json:"finished_at"`
	Steps      []pipelineStep `json:"steps"`
}

// pipelineStep は、API のパイプラインの step。
type pipelineStep struct {
	Name       string  `json:"name"`
	WorkloadID string  `json:"workload_id"`
	Status     string  `json:"status"`
	Output     *string `json:"output"`
}

// statuses は、step の状態を順に返す。
func (current pipeline) statuses() []string {
	result := make([]string, 0, len(current.Steps))
	for _, step := range current.Steps {
		result = append(result, step.Status)
	}
	return result
}

// decodePipeline は、応答をパイプラインとして読む。
func decodePipeline(test *testing.T, response apiResponse) pipeline {
	test.Helper()
	var result pipeline
	if err := json.Unmarshal(response.body, &result); err != nil {
		test.Fatalf("パイプラインの形で読めません: %v(%s)", err, response.body)
	}
	return result
}

// shellStep は、sh のスクリプトを動かす step を作る。
func shellStep(name, script string) map[string]any {
	return map[string]any{"name": name, "spec": map[string]any{"image": e2eImage, "command": []string{"sh"}, "args": []string{"-c", script}, "retries": 0}}
}

// createPipeline は、workspace(1GiB、/work)を持つパイプラインを作る。
func createPipeline(test *testing.T, tenantID, name string, timeoutSeconds int, steps ...map[string]any) pipeline {
	test.Helper()
	response := send(test, request{method: http.MethodPost, path: "/api/v1/tenants/" + tenantID + "/pipelines", body: map[string]any{
		"name": name, "timeout_seconds": timeoutSeconds, "workspace": map[string]any{"size_gib": 1, "path": "/work"}, "steps": steps,
	}})
	expectStatus(test, response, http.StatusAccepted)
	return decodePipeline(test, response)
}

// waitPipeline は、パイプラインが status で終わるのを待つ。
func waitPipeline(test *testing.T, id, status string) pipeline {
	test.Helper()
	var current pipeline
	eventually(test, pipelineTimeout, "パイプラインが終わること", func() (bool, string, error) {
		response := send(test, request{method: http.MethodGet, path: "/api/v1/pipelines/" + id})
		expectStatus(test, response, http.StatusOK)
		current = decodePipeline(test, response)
		return current.Status != "running", string(response.body), nil
	})
	if current.Status != status || current.FinishedAt == nil {
		test.Fatalf("%s で終わるはずが %+v でした", status, current)
	}
	return current
}

// waitWorkspaceGone は、Tenant の Volume の行と PVC が無くなるのを待つ。
func waitWorkspaceGone(test *testing.T, tenantID string) {
	test.Helper()
	eventually(test, 3*time.Minute, "workspace の Volume と PVC が消えること", func() (bool, string, error) {
		response := send(test, request{method: http.MethodGet, path: "/api/v1/tenants/" + tenantID + "/volumes"})
		var page struct {
			Items []volume `json:"items"`
		}
		if err := json.Unmarshal(response.body, &page); err != nil {
			return false, "", err
		}
		claims, err := env.kube.CoreV1().PersistentVolumeClaims("t-"+tenantID).List(test.Context(), metav1.ListOptions{})
		if err != nil {
			return false, "", err
		}
		return len(page.Items) == 0 && len(claims.Items) == 0, strconv.Itoa(len(page.Items)) + " Volume、" + strconv.Itoa(len(claims.Items)) + " PVC", nil
	})
}

// expectStatuses は、step の状態が順に want であることを確かめる。
func expectStatuses(test *testing.T, current pipeline, want ...string) {
	test.Helper()
	if got := current.statuses(); !sameStrings(got, want) {
		test.Fatalf("step は %v のはずが %v でした", want, got)
	}
}

// TestPipeline_Succeeds は、3 step が順に実行され、前の step が workspace に書いたファイルを次が読め、
// 秘密の値はその step にだけ渡り、終わると workspace が消えることを確かめる。
func TestPipeline_Succeeds(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-pipeline-ok", map[string]any{"workloads": 3, "volume_gib": 1})
	marker := randomHex(test, 6)
	first := shellStep("one", `sleep 5; printf '%s' "$TOKEN" > /work/a`)
	first["spec"].(map[string]any)["env"] = []map[string]any{{"name": "TOKEN", "value": marker, "secret": true}}
	created := createPipeline(test, tenantRow.ID, "ci", 600,
		first,
		shellStep("two", `test -z "$TOKEN" && cat /work/a > /work/b && printf two >> /work/b`),
		shellStep("three", `cat /work/b > /dev/termination-log`),
	)
	expectStatuses(test, created, "pending", "pending", "pending")
	response := send(test, request{method: http.MethodDelete, path: "/api/v1/workloads/" + created.Steps[1].WorkloadID})
	expectError(test, response, http.StatusConflict, "pipeline_step")

	finished := waitPipeline(test, created.ID, "succeeded")
	expectStatuses(test, finished, "succeeded", "succeeded", "succeeded")
	if output := finished.Steps[2].Output; output == nil || *output != marker+"two" {
		test.Errorf("前の step が書いた内容が読めるはずが %v でした", output)
	}
	waitWorkspaceGone(test, tenantRow.ID)
}

// TestPipeline_StepFails は、途中の step が失敗すると、後ろは実行されず skipped になることを確かめる。
func TestPipeline_StepFails(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-pipeline-fail", nil)
	created := createPipeline(test, tenantRow.ID, "ci", 600, shellStep("one", "true"), shellStep("two", "exit 3"), shellStep("three", "true"))

	finished := waitPipeline(test, created.ID, "failed")
	expectStatuses(test, finished, "succeeded", "failed", "skipped")
	if finished.Reason == nil || *finished.Reason != "step_failed" {
		test.Errorf("step_failed のはずが %v でした", finished.Reason)
	}
	if pods := podsOf(test, tenantRow.ID, finished.Steps[2].WorkloadID); len(pods) != 0 {
		test.Errorf("skipped の step は Pod を作らないはずが %d 個ありました", len(pods))
	}
	waitWorkspaceGone(test, tenantRow.ID)
}

// TestPipeline_Timeout は、全体の制限時間を超えると、動いている step が止まり、残りが skipped になることを確かめる。
func TestPipeline_Timeout(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-pipeline-timeout", nil)
	created := createPipeline(test, tenantRow.ID, "ci", 60, shellStep("one", "sleep 3600"), shellStep("two", "true"))

	finished := waitPipeline(test, created.ID, "failed")
	expectStatuses(test, finished, "failed", "skipped")
	if finished.Reason == nil || *finished.Reason != "timeout" {
		test.Errorf("timeout のはずが %v でした", finished.Reason)
	}
	eventually(test, 2*time.Minute, "動いていた step の Pod が消えること", func() (bool, string, error) {
		pods := len(podsOf(test, tenantRow.ID, finished.Steps[0].WorkloadID))
		return pods == 0, strconv.Itoa(pods) + " 個の Pod", nil
	})
	waitWorkspaceGone(test, tenantRow.ID)
}

// TestPipeline_Delete は、実行中に削除すると、job と Volume と行が消え、同じ name で作り直せることを確かめる。
func TestPipeline_Delete(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-pipeline-delete", nil)
	created := createPipeline(test, tenantRow.ID, "ci", 600, shellStep("one", "sleep 3600"), shellStep("two", "true"))
	waitWorkload(test, created.Steps[0].WorkloadID, "step が動くこと", pipelineTimeout, func(current workload) bool { return current.ReadyCount == 1 })

	response := send(test, request{method: http.MethodDelete, path: "/api/v1/pipelines/" + created.ID})
	expectStatus(test, response, http.StatusAccepted)
	if deleting := decodePipeline(test, response); deleting.Status != "deleting" {
		test.Fatalf("deleting のはずが %s でした", response.body)
	}
	eventually(test, 3*time.Minute, "パイプラインが消えること", func() (bool, string, error) {
		response := send(test, request{method: http.MethodGet, path: "/api/v1/pipelines/" + created.ID})
		return response.status == http.StatusNotFound, string(response.body), nil
	})
	if _, err := env.kube.BatchV1().Jobs("t-"+tenantRow.ID).Get(test.Context(), "ci-one", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		test.Errorf("Job は消えているはずが %v でした", err)
	}
	waitWorkspaceGone(test, tenantRow.ID)
	createPipeline(test, tenantRow.ID, "ci", 600, shellStep("one", "true"))
}
