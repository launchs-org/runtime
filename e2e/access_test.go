package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"
)

// accessEntry は、API のアクセスログの 1 件。
type accessEntry struct {
	Time       time.Time `json:"time"`
	WorkloadID string    `json:"workload_id"`
	Method     string    `json:"method"`
	Host       string    `json:"host"`
	Path       string    `json:"path"`
	Status     int       `json:"status"`
	DurationMS float64   `json:"duration_ms"`
	SentBytes  int64     `json:"sent_bytes"`
	ClientIP   *string   `json:"client_ip"`
}

// readAccesses は、Route のアクセスログを、絞り込みを付けて読む。
func readAccesses(test *testing.T, routeID, filter string) []accessEntry {
	test.Helper()
	response := send(test, request{method: http.MethodGet, path: "/api/v1/routes/" + routeID + "/access-logs?" + filter})
	expectStatus(test, response, http.StatusOK)
	var page struct {
		Items []accessEntry `json:"items"`
	}
	if err := json.Unmarshal(response.body, &page); err != nil {
		test.Fatal(err)
	}
	if strings.Contains(string(response.body), "e2e-secret") {
		test.Errorf("URL の ? から後ろが残っています: %s", response.body)
	}
	return page.Items
}

// TestAccessLogs_Recorded は、外からの要求が、その Route のアクセスログにだけ、番号とパスつきで出て、URL の ? から後ろが残らないことを確かめる。
func TestAccessLogs_Recorded(test *testing.T) {
	test.Parallel()
	const host = "access.example.com"
	tenantRow := createReadyTenant(test, "e2e-access", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("web", 1, webFields("web")))
	waitRunning(test, created.ID, 1)
	front := createRoute(test, tenantRow.ID, host+"/front", created.ID)
	other := createRoute(test, tenantRow.ID, host+"/other", created.ID)
	waitVisit(test, host, "/front/ready", http.StatusOK, "")
	waitVisit(test, host, "/other/ready", http.StatusOK, "")

	started := time.Now()
	if status, body := visit(test.Context(), host, "/front/page?token=e2e-secret"); status != http.StatusOK {
		test.Fatalf("開けるはずが %d %s でした", status, body)
	}
	var entries []accessEntry
	eventually(test, time.Minute, "アクセスログに出ること", func() (bool, string, error) {
		entries = readAccesses(test, front.ID, "path=/front/page&status=2xx")
		return len(entries) > 0, fmt.Sprintf("%+v", entries), nil
	})
	entry := entries[0]
	if len(entries) != 1 || entry.Path != "/front/page" || entry.Status != http.StatusOK || entry.Method != http.MethodGet || entry.Host != host ||
		entry.WorkloadID != created.ID || entry.DurationMS <= 0 || entry.SentBytes <= 0 || entry.Time.Sub(started).Abs() > time.Minute {
		test.Errorf("1 件が、そのまま出るはずが %+v でした", entries)
	}
	if entry.ClientIP == nil {
		test.Error("接続元が残っていません")
	} else if _, err := netip.ParseAddr(*entry.ClientIP); err != nil {
		test.Errorf("接続元が IP ではありません: %s", *entry.ClientIP)
	}
	if mixed := readAccesses(test, other.ID, "path=/front"); len(mixed) != 0 {
		test.Errorf("ほかの Route のものが混ざっています: %+v", mixed)
	}
	if failed := readAccesses(test, front.ID, "path=/front/page&status=5xx"); len(failed) != 0 {
		test.Errorf("番号で絞れていません: %+v", failed)
	}
}
