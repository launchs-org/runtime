package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/launchs-org/runner/workload/model"
)

// TestWorkloadController_RouteConflicts は、Route のために断った Workload の操作の code を確かめる。
func TestWorkloadController_RouteConflicts(test *testing.T) {
	for want, err := range map[string]error{"route_targets_workload": model.ErrRouteTargetsWorkload, "port_used_by_route": model.ErrPortUsedByRoute} {
		recorder := httptest.NewRecorder()
		writeWorkloadError(test.Context(), recorder, err)
		if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), `"`+want+`"`) {
			test.Errorf("409 %s のはずが %d %s でした", want, recorder.Code, recorder.Body.String())
		}
	}
}
