package e2e

import (
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
)

// platformScript は、実行基盤のサービスに届くかを確かめる sh のスクリプト。届くはずの先(インターネット)も、同じ Pod から確かめる。
// 先に少し待つのは、検証用の k3s では、NetworkPolicy が Pod の起動から約 1 秒の間は効かないため(dev-docs/concepts.md の「前提」)。
const platformScript = `reach() { nc -z -w 3 "$2" "$3" && echo "RESULT $1 reached" || echo "RESULT $1 blocked"; }
sleep 10
reach runner "$RUNNER_IP" 8080
reach runner_service runner.launchs-system.svc.cluster.local 8080
reach logger "$LOGGER_IP" 8080
reach logger_service logger.launchs-system.svc.cluster.local 8080
reach fluent_bit "$FLUENT_BIT_IP" 2020
reach internet registry-1.docker.io 443
echo PROBE_DONE; sleep 3600`

// podAddress は、実行基盤のサービスの Pod の IP を返す。
func podAddress(test *testing.T, service string) string {
	test.Helper()
	for _, pod := range servicePods(test, service) {
		if pod.DeletionTimestamp == nil && pod.Status.PodIP != "" {
			return pod.Status.PodIP
		}
	}
	test.Fatalf("%s の Pod がありません", service)
	return ""
}

// TestPlatform_Network は、実行基盤のサービスに、許したものからだけ届くことを確かめる。
// ほかのテストがサービスを止める(Pod の IP が変わる)間に動かないよう、並べて動かさない。
func TestPlatform_Network(test *testing.T) {
	addresses := map[string]string{"RUNNER_IP": podAddress(test, "runner"), "LOGGER_IP": podAddress(test, "logger"), "FLUENT_BIT_IP": podAddress(test, "fluent-bit")}
	var variables []map[string]any
	var podVariables []corev1.EnvVar
	for name, value := range addresses {
		variables = append(variables, map[string]any{"name": name, "value": value})
		podVariables = append(podVariables, corev1.EnvVar{Name: name, Value: value})
	}
	owner := createReadyTenant(test, "e2e-platform-network", nil)
	createWorkload(test, owner.ID, workloadBody("target", 0, nil))
	fromTenant := func(name string, extra map[string]any) string {
		spec := map[string]any{"command": []string{"sh", "-c", platformScript}, "env": variables}
		for key, value := range extra {
			spec[key] = value
		}
		created := createWorkload(test, owner.ID, workloadBody(name, 1, spec))
		return waitLogs(test, owner.ID, created.ID, "PROBE_DONE", 2*time.Minute)
	}
	cases := []struct {
		name, logs string
		runner     string // runner に届くか
	}{
		{name: "権限の無い Workload からは、どこにも届かない", logs: fromTenant("plain", nil), runner: "blocked"},
		{name: "権限のある Workload からは、runner にだけ届く", runner: "reached",
			logs: fromTenant("permitted", map[string]any{"api_permissions": []map[string]any{allow("workload.read", "target")}})},
		{name: "Tenant でない namespace からは、どこにも届かない", logs: runControlPod(test, "e2e-platform-outside", platformScript, podVariables), runner: "blocked"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			for _, want := range []string{
				"runner " + testCase.runner, "runner_service " + testCase.runner, "logger blocked", "logger_service blocked", "fluent_bit blocked", "internet reached",
			} {
				if !strings.Contains(testCase.logs, "RESULT "+want+"\n") {
					test.Errorf("%q のはずですが、ログは次のとおりです:\n%s", want, testCase.logs)
				}
			}
		})
	}
}
