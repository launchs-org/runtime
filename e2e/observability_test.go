package e2e

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// 段階 0(監視)の E2E テスト(dev-docs/specs/00b-observability.md)。
// 送った呼び出しのトレースの ID を自分で決めて、Collector と runner のログに、その ID が出るのを待って確かめる。

// observabilityTimeout は、送ったデータが Collector に届くのを待つ上限。
// トレースは 5 秒ごとのまとめ送りで、メトリクスは 1 秒ごと(compose.k3s.yaml)。
const observabilityTimeout = 40 * time.Second

// containerLogs は、コンテナの標準出力と標準エラーを読む。
func containerLogs(test *testing.T, container string) string {
	test.Helper()
	ctx, cancel := context.WithTimeout(test.Context(), 20*time.Second)
	defer cancel()
	// コンテナの名前は、task e2e:run が決めた環境変数から来る(テストを動かす人の入力ではない)
	output, err := exec.CommandContext(ctx, "docker", "logs", container).CombinedOutput() //nolint:gosec // 上のとおり
	if err != nil {
		test.Fatalf("コンテナ %s のログを読めません: %v(%s)", container, err, output)
	}
	return string(output)
}

// randomHex は、決まった長さ(バイト数)の乱数を 16 進の文字列にして返す。
func randomHex(test *testing.T, size int) string {
	test.Helper()
	buffer := make([]byte, size)
	if _, err := rand.Read(buffer); err != nil {
		test.Fatal(err)
	}
	return hex.EncodeToString(buffer)
}

// runner の API を呼ぶと、Collector にトレースとメトリクスが届き、runner のログに同じトレースの ID が入る。
func TestObservability_RunnerTraceReachesCollector(test *testing.T) {
	traceID := randomHex(test, 16)
	traceparent := "00-" + traceID + "-" + randomHex(test, 8) + "-01"
	empty := ""

	// 鍵が無いので 401 になる。エラーの呼び出しでも、計測されることを確かめる
	response := send(test, request{
		method: http.MethodGet, path: "/api/v1/unknown", authorization: &empty,
		headers: map[string]string{"traceparent": traceparent},
	})
	expectError(test, response, http.StatusUnauthorized, "unauthorized")

	eventually(test, observabilityTimeout, "Collector に、このトレースと runner のメトリクスが届くこと",
		func() (bool, string, error) {
			logs := containerLogs(test, env.collector)
			hasTrace := strings.Contains(logs, traceID)
			hasMetric := strings.Contains(logs, "launchs.api.requests")
			return hasTrace && hasMetric, "トレース: " + boolText(hasTrace) + "、メトリクス: " + boolText(hasMetric), nil
		})

	eventually(test, observabilityTimeout, "runner のログに、同じトレースの ID が入ること",
		func() (bool, string, error) {
			return strings.Contains(containerLogs(test, env.runner), `"trace_id":"`+traceID+`"`), "ログに無い", nil
		})
}

// reconciler と watcher が、リーダーかどうかの gauge を Collector に送っている。
func TestObservability_LeaderGaugeReachesCollector(test *testing.T) {
	eventually(test, observabilityTimeout, "reconciler と watcher の launchs.leader.active が Collector に届くこと",
		func() (bool, string, error) {
			logs := containerLogs(test, env.collector)
			hasGauge := strings.Contains(logs, "launchs.leader.active")
			hasReconciler := strings.Contains(logs, "service.name: Str(reconciler)")
			hasWatcher := strings.Contains(logs, "service.name: Str(watcher)")
			return hasGauge && hasReconciler && hasWatcher,
				"gauge: " + boolText(hasGauge) + "、reconciler: " + boolText(hasReconciler) + "、watcher: " + boolText(hasWatcher), nil
		})
}

// boolText は、待っている間の説明に使う「ある」「無い」を返す。
func boolText(found bool) string {
	if found {
		return "ある"
	}
	return "無い"
}
