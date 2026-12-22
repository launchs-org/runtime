package e2e

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"testing"
	"time"
)

// apiLogPage は、ログの API の応答。
type apiLogPage struct {
	Items []struct {
		Time       time.Time `json:"time"`
		WorkloadID string    `json:"workload_id"`
		Instance   string    `json:"instance"`
		Stream     string    `json:"stream"`
		Message    string    `json:"message"`
	} `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// getLogs は、ログの API を1回呼ぶ。
func getLogs(test *testing.T, path string, query url.Values) apiLogPage {
	test.Helper()
	response := send(test, request{method: http.MethodGet, path: path + "?" + query.Encode()})
	expectStatus(test, response, http.StatusOK)
	var page apiLogPage
	if err := json.Unmarshal(response.body, &page); err != nil {
		test.Fatalf("応答を読めません: %v(%s)", err, response.body)
	}
	return page
}

// allLogs は、続きが無くなるまでたどり、本文を古い順に返す。backward なら、後のページほど古い。
func allLogs(test *testing.T, path string, query url.Values, backward bool) []string {
	test.Helper()
	var result []string
	for range 100 {
		page := getLogs(test, path, query)
		messages := make([]string, 0, len(page.Items))
		for _, item := range page.Items {
			messages = append(messages, item.Message)
		}
		if backward {
			result = append(messages, result...)
		} else {
			result = append(result, messages...)
		}
		if page.NextCursor == nil {
			return result
		}
		query.Set("cursor", *page.NextCursor)
	}
	test.Fatal("ページが終わりません")
	return nil
}

// TestLogsAPI_ListAndAfterDelete は、ログの一覧を両方の向きと絞り込みで読めて、
// 消した Workload のログが Tenant のログの API で取れることを確かめる。
func TestLogsAPI_ListAndAfterDelete(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-logs-api", nil)
	// 1秒ずつ空けて、時刻の順を決める
	script := `for number in 1 2 3 4 5; do echo "LINE-$number"; sleep 1; done; echo "ERR-LINE" >&2; sleep 3600`
	created := createWorkload(test, tenantRow.ID, workloadBody("printer", 1, map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", script},
	}))
	waitRunning(test, created.ID, 1)
	db := openDatabase(test)
	waitLogRows(test, db, created.ID, "6 行が logs に入ること", func(rows []logRow) bool { return len(rows) >= 6 })

	path := "/api/v1/workloads/" + created.ID + "/logs"
	want := []string{"LINE-1", "LINE-2", "LINE-3", "LINE-4", "LINE-5", "ERR-LINE"}
	if got := allLogs(test, path, url.Values{"limit": {"2"}}, true); !slices.Equal(got, want) {
		test.Errorf("古い方へたどると %v のはずが %v でした", want, got)
	}
	since := "2000-01-01T00:00:00Z"
	if got := allLogs(test, path, url.Values{"limit": {"4"}, "since": {since}}, false); !slices.Equal(got, want) {
		test.Errorf("新しい方へたどると %v のはずが %v でした", want, got)
	}
	if got := allLogs(test, path, url.Values{"stream": {"stderr"}}, true); !slices.Equal(got, []string{"ERR-LINE"}) {
		test.Errorf("stderr は ERR-LINE だけのはずが %v でした", got)
	}

	page := getLogs(test, path, url.Values{})
	if len(page.Items) != 6 || page.NextCursor != nil {
		test.Fatalf("6 行で続き無しのはずが %+v でした", page)
	}
	if got := allLogs(test, path, url.Values{"instance": {page.Items[0].Instance}}, true); len(got) != 6 {
		test.Errorf("Instance で絞っても 6 行のはずが %v でした", got)
	}
	if got := allLogs(test, path, url.Values{"instance": {"no-such-pod"}}, true); len(got) != 0 {
		test.Errorf("無い Instance は 0 行のはずが %v でした", got)
	}
	third := page.Items[2].Time.Format(time.RFC3339Nano)
	if got := allLogs(test, path, url.Values{"since": {third}, "limit": {strconv.Itoa(1)}}, false); !slices.Equal(got, want[2:]) {
		test.Errorf("since は含むはずが %v でした", got)
	}
	if got := allLogs(test, path, url.Values{"until": {third}}, true); !slices.Equal(got, want[:2]) {
		test.Errorf("until は含まないはずが %v でした", got)
	}
	expectError(test, send(test, request{method: http.MethodGet, path: path + "?follow=true&limit=1"}), http.StatusBadRequest, "invalid_request")

	deleteWorkload(test, created.ID)
	eventually(test, 3*time.Minute, "Workload が消えること", func() (bool, string, error) {
		response := send(test, request{method: http.MethodGet, path: path})
		return response.status == http.StatusNotFound, strconv.Itoa(response.status), nil
	})
	remaining := getLogs(test, "/api/v1/tenants/"+tenantRow.ID+"/logs", url.Values{"workload_id": {created.ID}})
	if len(remaining.Items) != 6 || remaining.Items[0].WorkloadID != created.ID {
		test.Errorf("消した Workload の 6 行が取れるはずが %+v でした", remaining.Items)
	}
}
