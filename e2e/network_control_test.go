package e2e

import (
	"context"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// controlScript は、制限の無い namespace(default)から、同じ確認をする sh のスクリプト。
// 環境変数: TENANT_FQDN と TENANT_IP(Tenant の Workload)。
const controlScript = `reach() { nc -z -w 3 "$2" "$3" && echo "RESULT $1 reached" || echo "RESULT $1 blocked"; }
reach kube_dns_metrics kube-dns.kube-system.svc.cluster.local 9153
reach api_server kubernetes.default.svc.cluster.local 443
reach internet registry-1.docker.io 443
reach tenant_service "$TENANT_FQDN" 80
reach tenant_pod "$TENANT_IP" 80
echo PROBE_DONE; sleep 3600`

// runControlPod は、default namespace(NetworkPolicy が無い)に、確認用の Pod を直接置き、ログに PROBE_DONE が出るのを待って返す。
// テストの最後に消す。
func runControlPod(test *testing.T, name, script string, envVars []corev1.EnvVar) string {
	test.Helper()
	pods := env.kube.CoreV1().Pods("default")
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: map[string]string{"e2e": "control"}},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever,
			Containers:    []corev1.Container{{Name: "probe", Image: e2eImage, Command: []string{"sh", "-c", script}, Env: envVars}},
		},
	}
	if _, err := pods.Create(test.Context(), pod, metav1.CreateOptions{}); err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() {
		// 片付けなので、既に無い場合は失敗にしない。テストの context は終わっているので、新しい context を使う
		if err := pods.Delete(context.WithoutCancel(test.Context()), name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			test.Errorf("確認用の Pod を消せません: %v", err)
		}
	})
	var logs string
	eventually(test, 120*time.Second, "確認用の Pod のログに PROBE_DONE が出ること", func() (bool, string, error) {
		// 起動の前は読めない。待つ
		if stream, err := pods.GetLogs(name, &corev1.PodLogOptions{}).DoRaw(test.Context()); err == nil {
			logs = string(stream)
		}
		return strings.Contains(logs, "PROBE_DONE"), "ログに PROBE_DONE がまだありません", nil
	})
	return logs
}

// parseResults は、RESULT <名前> <結果> の行を、名前から結果への表にする。
func parseResults(logs string) map[string]string {
	results := map[string]string{}
	for _, line := range strings.Split(logs, "\n") {
		if fields := strings.Fields(line); len(fields) == 3 && fields[0] == "RESULT" {
			results[fields[1]] = fields[2]
		}
	}
	return results
}

// TestNetwork_ControlWithoutPolicy は、制限の無い namespace の Pod を対照にして、Tenant の制限が効いていることを確かめる。
// 同じスクリプトで、制限の無い Pod からは、kube-dns のメトリクスと API サーバーに届く(だから、Tenant の中から届かないのは、
// 制限のためだと分かる)。インターネットにも届く。一方で、制限の無い Pod からも、Tenant の Workload には届かない
// (受ける側の制限。Ingress コントローラーの namespace 以外からの通信は受けない)。
func TestNetwork_ControlWithoutPolicy(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-net-control", nil)
	server := createWorkload(test, tenantRow.ID, workloadBody("server", 1, map[string]any{"ports": []map[string]any{{"name": "http", "port": 80, "protocol": "http"}}}))
	waitRunning(test, server.ID, 1)
	pods := podsOf(test, tenantRow.ID, server.ID)
	if len(pods) != 1 || pods[0].Status.PodIP == "" {
		test.Fatalf("Tenant の Pod に IP があるはずが %+v でした", pods)
	}
	logs := runControlPod(test, "e2e-control-"+tenantRow.ID[:8], controlScript, []corev1.EnvVar{
		{Name: "TENANT_FQDN", Value: "server.t-" + tenantRow.ID + ".svc.cluster.local"},
		{Name: "TENANT_IP", Value: pods[0].Status.PodIP},
	})
	results := parseResults(logs)
	for name, want := range map[string]string{
		"kube_dns_metrics": "reached", "api_server": "reached", "internet": "reached", "tenant_service": "blocked", "tenant_pod": "blocked",
	} {
		if results[name] != want {
			test.Errorf("%s は %s のはずが %q でした。ログ:\n%s", name, want, results[name], logs)
		}
	}
}
