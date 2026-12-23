package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// workloadEvent は、API の状態の履歴の1件。
type workloadEvent struct {
	Time               time.Time `json:"time"`
	PreviousReadyCount *int      `json:"previous_ready_count"`
	Status             string    `json:"status"`
	ReadyCount         int       `json:"ready_count"`
	Count              *int      `json:"count"`
}

// instanceExit は、API の終わった Instance の1件。
type instanceExit struct {
	Instance   string    `json:"instance"`
	FinishedAt time.Time `json:"finished_at"`
	ExitCode   *int      `json:"exit_code"`
	Reason     string    `json:"reason"`
}

// readHistory は、履歴の一覧(新しい順)を読む。
func readHistory[Item any](test *testing.T, id, name string) []Item {
	test.Helper()
	response := send(test, request{method: http.MethodGet, path: "/api/v1/workloads/" + id + "/" + name})
	expectStatus(test, response, http.StatusOK)
	var page struct {
		Items []Item `json:"items"`
	}
	if err := json.Unmarshal(response.body, &page); err != nil {
		test.Fatal(err)
	}
	return page.Items
}

// waitExits は、condition を満たす終了が count 件になるまで待つ。
func waitExits(test *testing.T, id, description string, count int, condition func(exit instanceExit) bool) {
	test.Helper()
	eventually(test, 90*time.Second, description, func() (bool, string, error) {
		exits, matched := readHistory[instanceExit](test, id, "instance-exits"), 0
		for _, exit := range exits {
			if condition(exit) {
				matched++
			}
		}
		return matched >= count, fmt.Sprintf("%+v", exits), nil
	})
}

// TestHistory_InstanceGone は、Instance が1つ消えて直るまでが履歴に残り、消えた Instance の終わり方とログを後から読めることを確かめる。
func TestHistory_InstanceGone(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-history", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("web", 2, nil))
	waitRunning(test, created.ID, 2)
	gone := podsOf(test, tenantRow.ID, created.ID)[0].Name
	if err := env.kube.CoreV1().Pods("t-"+tenantRow.ID).Delete(test.Context(), gone, metav1.DeleteOptions{}); err != nil {
		test.Fatal(err)
	}

	waitExits(test, created.ID, "消した Instance が、止められたものとして終了コードつきで残ること", 1, func(exit instanceExit) bool {
		return exit.Instance == gone && exit.Reason == "stopped" && exit.ExitCode != nil
	})
	eventually(test, 90*time.Second, "2 台 → 1 台 → 2 台が、履歴に残ること", func() (bool, string, error) {
		events := readHistory[workloadEvent](test, created.ID, "events")
		// 新しい順なので、戻った記録の後ろに、減った記録がある
		recovered := false
		for _, event := range events {
			switch {
			case event.PreviousReadyCount == nil:
			case *event.PreviousReadyCount == 1 && event.ReadyCount == 2:
				recovered = true
			case recovered && *event.PreviousReadyCount == 2 && event.ReadyCount == 1:
				return true, "", nil
			}
		}
		return false, fmt.Sprintf("%+v", events), nil
	})
	eventually(test, 60*time.Second, "消えた Instance のログを、名前で絞って読めること", func() (bool, string, error) {
		response := send(test, request{method: http.MethodGet, path: "/api/v1/workloads/" + created.ID + "/logs?instance=" + gone})
		var page struct {
			Items []json.RawMessage `json:"items"`
		}
		err := json.Unmarshal(response.body, &page)
		return len(page.Items) > 0, "ログがまだありません", err
	})
}

// TestHistory_Crash は、同じ Instance の中で落ちて再起動するたびに、終了コードが残ることを確かめる。
func TestHistory_Crash(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-history-crash", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("crash", 1, map[string]any{"command": []string{"sh", "-c", "sleep 1; exit 3"}}))
	waitExits(test, created.ID, "落ちるたびに 1 件ずつ残ること", 2, func(exit instanceExit) bool {
		return exit.Reason == "failed" && exit.ExitCode != nil && *exit.ExitCode == 3
	})
}

// TestHistory_Job は、終わった job の履歴と終了が、Pod を消した後も残ることを確かめる。
func TestHistory_Job(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-history-job", nil)
	created := createWorkload(test, tenantRow.ID, map[string]any{"name": "once", "type": "job", "spec": map[string]any{"image": e2eImage, "command": []string{"true"}}})
	waitWorkload(test, created.ID, "job が成功すること", workloadReadyTimeout, func(current workload) bool { return current.Status == "succeeded" })
	waitExits(test, created.ID, "終わった Instance が残ること", 1, func(exit instanceExit) bool {
		return exit.Reason == "completed" && exit.ExitCode != nil && *exit.ExitCode == 0
	})
	if events := readHistory[workloadEvent](test, created.ID, "events"); len(events) == 0 || events[0].Status != "succeeded" || events[0].Count != nil {
		test.Errorf("一番新しい履歴は succeeded のはずが %+v でした", events)
	}
}
