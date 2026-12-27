package controller

import "testing"

// TestPipelineController_Routes は、パイプラインの API が、どれも PaaS の鍵だけで使える(Workload の鍵に開かない)ことを確かめる。
func TestPipelineController_Routes(test *testing.T) {
	routes := NewPipelineController(nil).Routes()
	if len(routes) != 4 {
		test.Fatalf("4 つのはずが %d でした", len(routes))
	}
	for _, route := range routes {
		if route.Action != "" || route.Filtered || route.Follow {
			test.Errorf("%s は Workload の鍵に開いてはいけません", route.Pattern)
		}
	}
}
