package e2e

import (
	"net/http"
	"strconv"
	"testing"
	"time"
)

// hasReason は、Workload の reasons に code があるかを返す。
func hasReason(current workload, code string) bool {
	for _, item := range current.Reasons {
		if item.Code == code {
			return true
		}
	}
	return false
}

// reasonCodes は、Workload の reasons の code を、並びのまま返す。
func reasonCodes(current workload) []string {
	var codes []string
	for _, item := range current.Reasons {
		codes = append(codes, item.Code)
	}
	return codes
}

// waitReason は、Workload の reasons に code が入るのを待つ。
func waitReason(test *testing.T, id, code string, timeout time.Duration) workload {
	test.Helper()
	return waitWorkload(test, id, "reasons に "+code+" が入ること", timeout, func(current workload) bool { return hasReason(current, code) })
}

// waitDegraded は、Workload が degraded になり、reasons に code が入るのを待つ。
func waitDegraded(test *testing.T, id, code string, timeout time.Duration) workload {
	test.Helper()
	var current workload
	eventually(test, timeout, "degraded で reasons に "+code+" が入ること", func() (bool, string, error) {
		current = getWorkload(test, id)
		return current.Status == "degraded" && hasReason(current, code), summarize(current) + " | " + describePods(test, current.TenantID, id), nil
	})
	return current
}

// describePods は、失敗したときの手がかりとして、Pod のコンテナの状態を1行にする。
func describePods(test *testing.T, tenantID, workloadID string) string {
	test.Helper()
	text := ""
	for _, pod := range podsOf(test, tenantID, workloadID) {
		for _, status := range pod.Status.ContainerStatuses {
			text += pod.Labels["launchs.org/spec-version"] + ":" + string(pod.Status.Phase) + " ready=" + strconv.FormatBool(status.Ready) + " restarts=" + strconv.Itoa(int(status.RestartCount))
			if status.State.Waiting != nil {
				text += " waiting=" + status.State.Waiting.Reason
			}
			if last := status.LastTerminationState.Terminated; last != nil {
				text += " last=" + last.Reason + "/" + strconv.Itoa(int(last.ExitCode))
			}
			text += "; "
		}
	}
	return text
}

// restartWorkload は、再起動を指示し(202)、読んだ Workload を返す。
func restartWorkload(test *testing.T, id string) workload {
	test.Helper()
	response := send(test, request{method: http.MethodPost, path: "/api/v1/workloads/" + id + "/restart"})
	expectStatus(test, response, http.StatusAccepted)
	return decodeWorkload(test, response)
}

// httpPort は、80 番の http のポートの項目を返す。
func httpPort() []map[string]any {
	return []map[string]any{{"name": "http", "port": 80, "protocol": "http"}}
}
