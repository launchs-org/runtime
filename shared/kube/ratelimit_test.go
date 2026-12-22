package kube

import (
	"testing"

	"k8s.io/client-go/rest"
)

// TestClient_TuneRateLimit は、呼び出し回数の制限が client-go の既定(5 QPS、バースト 10)より上がることを確かめる。
func TestClient_TuneRateLimit(test *testing.T) {
	restConfig := &rest.Config{}
	tuneRateLimit(restConfig)
	if restConfig.QPS != 100 || restConfig.Burst != 200 {
		test.Errorf("100 QPS、バースト 200 のはずが %v、%d でした", restConfig.QPS, restConfig.Burst)
	}
}
