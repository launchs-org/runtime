package e2e

import (
	"strconv"
	"testing"
	"time"
)

// portServerFields は、指定したポートで、決まった本文を返す nginx の Spec の項目を作る。
// nginx の設定をファイルで差し替えて、ポートと本文を決める。本文で、どの版の Pod に届いたかが分かる。
func portServerFields(port int, body string, extra map[string]any) map[string]any {
	config := "server { listen " + strconv.Itoa(port) + "; location / { return 200 \"" + body + "\"; } }\n"
	fields := map[string]any{
		"files": []map[string]any{{"path": "/etc/nginx/conf.d/default.conf", "content": config}},
		"ports": []map[string]any{{"name": "http", "port": port, "protocol": "http"}},
	}
	for key, value := range extra {
		fields[key] = value
	}
	return fields
}

// portProbeScript は、server の 80 番と 81 番に、1 秒ごとに問い合わせ、本文を R<番号> <本文か FAIL> の行で出す sh のスクリプト。
const portProbeScript = `while true; do for p in 80 81; do echo "R$p $(wget -q -T 2 -O - http://server:$p/ 2>/dev/null || echo FAIL)"; done; sleep 1; done`

// TestDeploy_PortChanges は、デプロイでポートが変わる間の通信を確かめる。
//   - 番号を変えるデプロイの途中(新しい版が起動に失敗して、古い版が動き続ける間)は、Service に古い番号も残り、
//     同じ Tenant から古い番号で、古い版の Pod に届き続ける。入れ替えが終わったら、新しい番号だけになる
//   - ポートを無くすと、入れ替えが終わってから Service が消え、足すと作られる
//   - 同じ番号の TCP と UDP のポートを持てる
func TestDeploy_PortChanges(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-deploy-ports", nil)
	namespace := "t-" + tenantRow.ID
	server := createWorkload(test, tenantRow.ID, workloadBody("server", 1, portServerFields(80, "p80", nil)))
	waitDeployed(test, server.ID, 1, 1)
	probe := createWorkload(test, tenantRow.ID, workloadBody("probe", 1, map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", portProbeScript},
	}))
	waitDeployed(test, probe.ID, 1, 1)
	waitLogs(test, tenantRow.ID, probe.ID, "R80 p80", 60*time.Second)
	waitServicePorts(test, namespace, "server", []string{"80/TCP"})

	// 番号を 81 に変え、新しい版は起動に失敗する(すぐ終わる)。古い版は動き続け、Service には 81 が足され、80 も残る
	crashing := portServerFields(81, "p81-crash", map[string]any{"command": []string{"sh"}, "args": []string{"-c", "exit 1"}})
	if changed := deploySpec(test, server.ID, crashing); changed.SpecVersion != 2 || changed.InternalAddress == nil {
		test.Fatalf("版 2 でアドレスがあるはずが %+v でした", changed)
	}
	waitServicePorts(test, namespace, "server", []string{"80/TCP", "81/TCP"})
	waitRecentLogs(test, tenantRow.ID, probe.ID, "R80 p80", 60*time.Second)
	if current := getWorkload(test, server.ID); current.Status == "running" {
		test.Errorf("新しい版が起動しない間は running にならないはずが %+v でした", current)
	}

	// 動く版を送ると、新しい番号で、新しい Pod に届く。入れ替えが終わったら、古い番号は Service から無くなる
	deploySpec(test, server.ID, portServerFields(81, "p81", nil))
	waitDeployed(test, server.ID, 3, 1)
	waitLogs(test, tenantRow.ID, probe.ID, "R81 p81", 60*time.Second)
	waitServicePorts(test, namespace, "server", []string{"81/TCP"})

	// ポートを無くすと Service が消える。アドレスも無くなる
	if none := deploySpec(test, server.ID, map[string]any{}); none.InternalAddress != nil || none.SpecVersion != 4 {
		test.Fatalf("版 4 でポートが無いので、アドレスが無いはずが %+v でした", none)
	}
	waitServicePorts(test, namespace, "server", nil)
	waitDeployed(test, server.ID, 4, 1)

	// ポートを足すと Service が作られ、届く
	if added := deploySpec(test, server.ID, portServerFields(80, "p80b", nil)); added.InternalAddress == nil {
		test.Fatalf("ポートがあるので、アドレスがあるはずが %+v でした", added)
	}
	waitServicePorts(test, namespace, "server", []string{"80/TCP"})
	waitDeployed(test, server.ID, 5, 1)
	waitLogs(test, tenantRow.ID, probe.ID, "R80 p80b", 60*time.Second)

	assertSameNumberTCPAndUDP(test, tenantRow.ID, server.ID, probe.ID)
}

// assertSameNumberTCPAndUDP は、同じ番号の TCP と UDP のポートを持つ版が、デプロイできて、TCP に届くことを確かめる。
func assertSameNumberTCPAndUDP(test *testing.T, tenantID, serverID, probeID string) {
	test.Helper()
	fields := portServerFields(80, "p80c", nil)
	fields["ports"] = []map[string]any{{"name": "http", "port": 80, "protocol": "http"}, {"name": "dns", "port": 80, "protocol": "udp"}}
	deploySpec(test, serverID, fields)
	waitServicePorts(test, "t-"+tenantID, "server", []string{"80/TCP", "80/UDP"})
	waitDeployed(test, serverID, 6, 1)
	waitLogs(test, tenantID, probeID, "R80 p80c", 60*time.Second)
}
