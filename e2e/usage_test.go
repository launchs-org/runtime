package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// usagePoint は、API の使用量の 1 つの点。
type usagePoint struct {
	Time           time.Time `json:"time"`
	Instances      int       `json:"instances"`
	CPUMillisAvg   float64   `json:"cpu_millis_avg"`
	MemoryBytesMax int64     `json:"memory_bytes_max"`
	ReceivedBytes  *int64    `json:"received_bytes"`
}

// readUsage は、直前の 1 時間の使用量を 30 秒ごとに読む。
func readUsage(test *testing.T, id string) []usagePoint {
	test.Helper()
	response := send(test, request{method: http.MethodGet, path: "/api/v1/workloads/" + id + "/usage?step=30"})
	expectStatus(test, response, http.StatusOK)
	var usage struct {
		Points []usagePoint `json:"points"`
	}
	if err := json.Unmarshal(response.body, &usage); err != nil {
		test.Fatal(err)
	}
	return usage.Points
}

// TestUsage_FollowsLoad は、CPU を使う Workload だけ使用量が上がり、使わない Workload に混ざらず、止めると点が増えなくなることを確かめる。
func TestUsage_FollowsLoad(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-usage", nil)
	resources := map[string]any{"cpu_millis": 200, "memory_mib": 64}
	busy := createWorkload(test, tenantRow.ID, workloadBody("busy", 1, map[string]any{"resources": resources, "command": []string{"sh", "-c", "while :; do :; done"}}))
	idle := createWorkload(test, tenantRow.ID, workloadBody("idle", 1, map[string]any{"resources": resources, "command": []string{"sleep", "3600"}}))
	waitRunning(test, busy.ID, 1)
	waitRunning(test, idle.ID, 1)

	eventually(test, 2*time.Minute, "CPU を使い切る Workload の使用量が、1 コアの近くまで上がること(CPU の指定は確保する量で、上限ではない)", func() (bool, string, error) {
		points := readUsage(test, busy.ID)
		if len(points) == 0 {
			return false, "点がありません", nil
		}
		last := points[len(points)-1]
		return last.CPUMillisAvg > 150 && last.CPUMillisAvg < 1300 && last.MemoryBytesMax > 0 && last.Instances == 1 && last.ReceivedBytes != nil, fmt.Sprintf("%+v", last), nil
	})
	eventually(test, time.Minute, "使わない Workload の使用量も出ること", func() (bool, string, error) {
		return len(readUsage(test, idle.ID)) > 0, "点がありません", nil
	})
	for _, point := range readUsage(test, idle.ID) {
		if point.CPUMillisAvg > 50 {
			test.Errorf("何もしない Workload に、ほかの使用量が混ざっています: %+v", point)
		}
	}

	scaleWorkload(test, busy.ID, 0)
	eventually(test, 2*time.Minute, "止めると、新しい点が増えなくなること", func() (bool, string, error) {
		points := readUsage(test, busy.ID)
		last := points[len(points)-1].Time
		return time.Since(last) > 80*time.Second, last.String(), nil
	})
}
