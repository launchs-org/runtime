package e2e

import (
	"strings"
	"testing"
	"time"
)

// linkLocalCommand は、自分の eth0 の IPv6 リンクローカルアドレスを LINKLOCAL <アドレス> の行で出してから、nginx を起動する sh のスクリプト。
// nginx は、公式イメージの起動の手順(docker-entrypoint.sh)が、IPv6 でも待ち受ける設定を足すので、その手順を通して起動する。
const linkLocalCommand = `ip -6 addr show dev eth0 | grep -o 'fe80:[0-9a-f:]*' | head -1 | sed 's/^/LINKLOCAL /'; ` +
	`echo PEER_UP; exec /docker-entrypoint.sh nginx -g 'daemon off;'`

// ipv6Script は、IPv6 のリンクローカルのアドレスへの通信を確かめる sh のスクリプト。環境変数: OTHER_LL(別の Tenant の Pod)。
// 先に、自分自身のアドレスに届くことで、アドレスの書き方(%eth0)と、確認の方法(nc)が正しいことを示す。
// これが届かなければ、「他の Tenant に届かない」は、確かめ方の誤りかもしれず、確かめたことにならない。
const ipv6Script = `reach() { nc -z -w 3 "$2" "$3" && echo "RESULT $1 reached" || echo "RESULT $1 blocked"; }
SELF=$(ip -6 addr show dev eth0 | grep -o 'fe80:[0-9a-f:]*' | head -1)
echo "SELF $SELF"
(while true; do nc -l -p 8080 >/dev/null 2>&1; done) &
sleep 2
reach self_ll "$SELF%eth0" 8080
reach other_ll "$OTHER_LL%eth0" 80
echo PROBE_DONE; sleep 3600`

// linkLocalOf は、ログから、LINKLOCAL の行のアドレスを取り出す。
func linkLocalOf(test *testing.T, logs string) string {
	test.Helper()
	for _, line := range strings.Split(logs, "\n") {
		if fields := strings.Fields(line); len(fields) == 2 && fields[0] == "LINKLOCAL" {
			return fields[1]
		}
	}
	test.Fatalf("ログに LINKLOCAL の行があるはずが、次のとおりでした:\n%s", logs)
	return ""
}

// TestNetwork_IPv6LinkLocal は、別の Tenant の Pod に、IPv6 のリンクローカルのアドレスで届かないことを確かめる。
// k3s 付属の NetworkPolicy は IPv4 だけを制限するので、何もしなければ、同じノードの Pod どうしは、IPv6 で届いてしまう
// (dev-docs/operations.md の「クラスタに求めること」)。検証用のクラスタでは、task k3s:ip6tables が、ノードで IPv6 を落とす。
func TestNetwork_IPv6LinkLocal(test *testing.T) {
	test.Parallel()
	tenantA := createReadyTenant(test, "e2e-v6-a", nil)
	tenantB := createReadyTenant(test, "e2e-v6-b", nil)
	peer := createWorkload(test, tenantB.ID, workloadBody("peer", 1, map[string]any{"command": []string{"sh"}, "args": []string{"-c", linkLocalCommand}}))
	waitRunning(test, peer.ID, 1)
	peerLogs := waitLogs(test, tenantB.ID, peer.ID, "PEER_UP", 60*time.Second)
	otherLL := linkLocalOf(test, peerLogs)

	probe := createWorkload(test, tenantA.ID, workloadBody("probe", 1, map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", ipv6Script},
		"env": []map[string]any{{"name": "OTHER_LL", "value": otherLL}},
	}))
	waitRunning(test, probe.ID, 1)
	logs := waitLogs(test, tenantA.ID, probe.ID, "PROBE_DONE", 120*time.Second)
	results := parseResults(logs)
	// 確かめ方が正しいこと: 自分自身のアドレスに届く
	if results["self_ll"] != "reached" {
		test.Fatalf("自分自身のリンクローカルのアドレスに届くはずが %q でした(確かめ方が正しくありません)。ログ:\n%s", results["self_ll"], logs)
	}
	if results["other_ll"] != "blocked" {
		test.Errorf("別の Tenant の Pod(%s)には届かないはずが %q でした。ログ:\n%s", otherLL, results["other_ll"], logs)
	}
}
