package e2e

import (
	"strings"
	"testing"
	"time"
)

// probeScript は、通信の確認をして、結果を RESULT <名前> <結果> の行で標準出力に出す sh のスクリプト。
// 最後に PROBE_DONE を出し、動き続ける。環境変数: NS(自分の namespace)、OTHER_FQDN と OTHER_IP(別の Tenant の Workload)。
//
// 「届かない」を、DNS や起動の失敗と取り違えないために、同じ Pod から届くはずの先(同じ Tenant の Workload、クラスタの DNS)
// への確認も同じスクリプトで行う。最初に、同じ Tenant の Workload に届くまで待つ(Pod の起動直後の準備を待つため)。
const probeScript = `reach() { nc -z -w 3 "$2" "$3" && echo "RESULT $1 reached" || echo "RESULT $1 blocked"; }
i=0; until nc -z -w 2 server 80; do i=$((i+1)); [ $i -gt 30 ] && break; sleep 1; done
reach same_name server 80
reach same_fqdn server.$NS.svc.cluster.local 80
wget -q -T 3 -O /dev/null http://server:80/ && echo "RESULT same_http reached" || echo "RESULT same_http blocked"
nslookup kubernetes.default.svc.cluster.local >/dev/null 2>&1 && echo "RESULT dns ok" || echo "RESULT dns failed"
nslookup "$OTHER_FQDN" >/dev/null 2>&1 && echo "RESULT other_dns ok" || echo "RESULT other_dns failed"
reach other_service "$OTHER_FQDN" 80
reach other_pod "$OTHER_IP" 80
reach kube_dns_metrics kube-dns.kube-system.svc.cluster.local 9153
reach api_server kubernetes.default.svc.cluster.local 443
reach metadata 169.254.169.254 80
reach internet registry-1.docker.io 443
echo PROBE_DONE; sleep 3600`

// TestNetwork_TenantIsolation は、通信の制限(段階 1 から持ち越し)を確かめる。
// 同じ Tenant の中には name だけで届き、クラスタの DNS で名前を引ける。
// 他の Tenant、kube-system、Kubernetes の API サーバーには届かず、インターネットには届く。
//
// メタデータ(169.254.169.254)は、検証用のクラスタ(Docker の中の k3s)には、そもそも応答する相手が無いので、
// 「塞いでいるから届かない」と「相手がいないから届かない」を区別できない。ここの metadata の確認は、塞ぐ規則が
// 入ったことの確認にはならず、塞ぎ方(EGRESS_BLOCKED_CIDRS に常に入れる)は manifest のテストで確かめている。
// 本物のメタデータがあるクラウドでの確認は、運用で行う(dev-docs/operations.md)。
func TestNetwork_TenantIsolation(test *testing.T) {
	test.Parallel()
	tenantA := createReadyTenant(test, "e2e-net-a", nil)
	tenantB := createReadyTenant(test, "e2e-net-b", nil)
	port := []map[string]any{{"name": "http", "port": 80, "protocol": "http"}}

	server := createWorkload(test, tenantA.ID, workloadBody("server", 1, map[string]any{"ports": port}))
	other := createWorkload(test, tenantB.ID, workloadBody("other", 1, map[string]any{"ports": port}))
	waitRunning(test, server.ID, 1)
	waitRunning(test, other.ID, 1)
	otherPods := podsOf(test, tenantB.ID, other.ID)
	if len(otherPods) != 1 || otherPods[0].Status.PodIP == "" {
		test.Fatalf("別の Tenant の Pod に IP があるはずが %+v でした", otherPods)
	}

	probe := createWorkload(test, tenantA.ID, workloadBody("probe", 1, map[string]any{
		"command": []string{"sh"},
		"args":    []string{"-c", probeScript},
		"env": []map[string]any{
			{"name": "NS", "value": "t-" + tenantA.ID},
			{"name": "OTHER_FQDN", "value": "other.t-" + tenantB.ID + ".svc.cluster.local"},
			{"name": "OTHER_IP", "value": otherPods[0].Status.PodIP},
		},
	}))
	waitRunning(test, probe.ID, 1)
	logs := waitLogs(test, tenantA.ID, probe.ID, "PROBE_DONE", 120*time.Second)

	results := map[string]string{}
	for _, line := range strings.Split(logs, "\n") {
		if fields := strings.Fields(line); len(fields) == 3 && fields[0] == "RESULT" {
			results[fields[1]] = fields[2]
		}
	}
	// 届くはずの先(同じ Pod から)。ここが失敗するなら、下の「届かない」は、起動や DNS の失敗かもしれず、確かめたことにならない
	for name, want := range map[string]string{
		"same_name": "reached", "same_fqdn": "reached", "same_http": "reached", "dns": "ok", "other_dns": "ok", "internet": "reached",
	} {
		if results[name] != want {
			test.Fatalf("%s は %s のはずが %q でした。ログ:\n%s", name, want, results[name], logs)
		}
	}
	for _, name := range []string{"other_service", "other_pod", "kube_dns_metrics", "api_server", "metadata"} {
		if results[name] != "blocked" {
			test.Errorf("%s には届かないはずが %q でした。ログ:\n%s", name, results[name], logs)
		}
	}
}
