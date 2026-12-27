package cluster

import (
	"testing"

	"github.com/launchs-org/reconciler/workload/model"
)

// TestClient_JobDeadline は、Job の時間の上限が、step の timeout_seconds と全体の残り時間の短い方になり、
// パイプラインでない job では変わらないことを確かめる。
func TestClient_JobDeadline(test *testing.T) {
	for _, testCase := range []struct {
		remaining int
		want      int64
	}{{0, 3600}, {60, 60}, {7200, 3600}} {
		workload := model.Workload{Spec: model.Spec{TimeoutSeconds: 3600}, MaxRunSeconds: testCase.remaining}
		if got := jobDeadline(workload); got != testCase.want {
			test.Errorf("残り %d 秒なら %d のはずが %d でした", testCase.remaining, testCase.want, got)
		}
	}
}
