package e2e

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// truncationMarker は、logger が長すぎる行の末尾に付ける印(dev-docs/specs/07-logs.md)。
const truncationMarker = "…(切り詰めました)"

// maxLineBytes は、logger の行の長さの上限(LOG_MAX_LINE_BYTES の既定)。
const maxLineBytes = 65536

// collectScript は、標準出力、標準エラー、16KiB を超える行、上限を超える行を出して、動き続ける sh のスクリプト。
// {{marker}} は、ほかのテストの行と区別するための印。
const collectScript = `echo "OUT-{{marker}}"; echo "ERR-{{marker}}" >&2;
printf 'LONG-%s-END\n' "$(head -c 20000 /dev/zero | tr '\0' x)";
printf 'HUGE-%s-END\n' "$(head -c 70000 /dev/zero | tr '\0' y)";
sleep 3600`

// TestLogs_CollectsStreamsAndLongLines は、Workload の標準出力と標準エラーが、stream、版、Instance、時刻つきで logs に入り、
// 16KiB を超える行が1行に戻り、上限を超える行が切られることを確かめる。
func TestLogs_CollectsStreamsAndLongLines(test *testing.T) {
	test.Parallel()
	startedAt := time.Now()
	marker := randomHex(test, 6)
	tenantRow := createReadyTenant(test, "e2e-logs-collect", nil)
	script := strings.ReplaceAll(collectScript, "{{marker}}", marker)
	created := createWorkload(test, tenantRow.ID, workloadBody("collect", 1, map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", script},
	}))
	running := waitRunning(test, created.ID, 1)
	pods := podsOf(test, tenantRow.ID, created.ID)
	if len(pods) != 1 {
		test.Fatalf("Pod が 1 つのはずが %d 個でした", len(pods))
	}

	db := openDatabase(test)
	rows := waitLogRows(test, db, created.ID, "4 種類の行が logs に入ること", func(rows []logRow) bool { return len(rows) >= 4 })

	out, found := findRow(rows, "OUT-"+marker)
	if !found {
		test.Fatalf("標準出力の行がありません: %d 行", len(rows))
	}
	if out.Stream != "stdout" || out.SpecVersion != running.SpecVersion || out.Instance != pods[0].Name ||
		out.TenantID != tenantRow.ID || out.WorkloadID != created.ID {
		test.Errorf("標準出力の行の列が違います: %+v(Pod %s、版 %d)", out, pods[0].Name, running.SpecVersion)
	}
	if out.Time.Before(startedAt.Add(-time.Minute)) || out.Time.After(time.Now().Add(time.Minute)) {
		test.Errorf("時刻が、コンテナが出力した時刻になっていません: %v", out.Time)
	}
	if out.Time.Nanosecond()%1000 != 0 {
		test.Errorf("時刻がマイクロ秒を超える精度です: %v", out.Time)
	}
	if errRow, found := findRow(rows, "ERR-"+marker); !found || errRow.Stream != "stderr" {
		test.Errorf("標準エラーの行が stderr で入っていません: %+v %v", errRow, found)
	}

	long := "LONG-" + strings.Repeat("x", 20000) + "-END"
	if longRow, found := findRow(rows, long); !found || longRow.Stream != "stdout" {
		test.Errorf("16KiB を超える行が、1行に戻って入っていません(%d 行中)", len(rows))
	}
	assertHugeRowTruncated(test, rows)
}

// assertHugeRowTruncated は、上限を超えた行が、上限の長さで切られ、末尾に印が付いていることを確かめる。
func assertHugeRowTruncated(test *testing.T, rows []logRow) {
	test.Helper()
	for _, row := range rows {
		if !strings.HasPrefix(row.Message, "HUGE-yyyy") {
			continue
		}
		if !strings.HasSuffix(row.Message, truncationMarker) || len(row.Message) != maxLineBytes+len(truncationMarker) {
			test.Errorf("上限(%d バイト)で切って印を付けるはずが、長さ %d、末尾 %q でした", maxLineBytes, len(row.Message), row.Message[len(row.Message)-20:])
		}
		return
	}
	test.Error("上限を超える行が入っていません")
}

// tickScript は、1秒ごとに番号つきの行を出し続ける sh のスクリプト。
const tickScript = `i=0; while true; do echo "TICK-$i"; i=$((i+1)); sleep 1; done`

// highestTick は、Pod のログにある TICK の番号のうち、最大のものを返す(まだ無ければ -1)。
func highestTick(test *testing.T, tenantID, workloadID string) int {
	test.Helper()
	highest := -1
	for _, pod := range podsOf(test, tenantID, workloadID) {
		text, err := podLogs(test.Context(), tenantID, pod.Name)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(text, "\n") {
			if number, found := strings.CutPrefix(line, "TICK-"); found {
				if value, err := strconv.Atoi(number); err == nil && value > highest {
					highest = value
				}
			}
		}
	}
	return highest
}

// waitLoggerHealthy は、logger の /healthz が 200 を返すのを待つ。
func waitLoggerHealthy(test *testing.T) {
	test.Helper()
	eventually(test, 60*time.Second, "logger の /healthz が 200 になること", func() (bool, string, error) {
		httpRequest, err := http.NewRequestWithContext(test.Context(), http.MethodGet, env.loggerURL+"/healthz", http.NoBody)
		if err != nil {
			return false, "", err
		}
		response, err := httpClient.Do(httpRequest)
		if err != nil {
			return false, err.Error(), nil //nolint:nilerr // 起動を待つ間のつながらない失敗は、エラーにせず、次の確認でやり直す
		}
		_ = response.Body.Close() // 確認だけなので、閉じる失敗は見ない
		return response.StatusCode == http.StatusOK, response.Status, nil
	})
}

// TestLogs_SurvivesLoggerDowntime は、logger を止めている間に出たログが、再開した後に、1行も欠けずに入ることを確かめる。
// logger を止めるので、並べて動かさない(ほかのログのテストは、並列の組なので、これが終わってから動く)。
func TestLogs_SurvivesLoggerDowntime(test *testing.T) {
	tenantRow := createReadyTenant(test, "e2e-logs-downtime", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("ticker", 1, map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", tickScript},
	}))
	waitRunning(test, created.ID, 1)
	db := openDatabase(test)
	waitLogRows(test, db, created.ID, "止める前の行が入ること", func(rows []logRow) bool {
		_, found := findRow(rows, "TICK-3")
		return found
	})

	// どこで失敗しても、logger を戻して終わる(ほかのテストに影響させないため)
	test.Cleanup(func() { dockerRun(test, "start", env.logger) })
	dockerRun(test, "stop", env.logger)
	stoppedAt := highestTick(test, tenantRow.ID, created.ID)
	target := stoppedAt + 6
	eventually(test, 60*time.Second, "logger が止まっている間に、Workload が行を出し続けること", func() (bool, string, error) {
		current := highestTick(test, tenantRow.ID, created.ID)
		return current >= target, "TICK-" + strconv.Itoa(current), nil
	})
	dockerRun(test, "start", env.logger)
	waitLoggerHealthy(test)

	// 送り直しは、塊ごとに間隔が違うので、後の行が先に届くことがある。0 から target までが全部そろうのを待つ
	missing := func(rows []logRow) []string {
		var absent []string
		for tick := 0; tick <= target; tick++ {
			if _, found := findRow(rows, "TICK-"+strconv.Itoa(tick)); !found {
				absent = append(absent, "TICK-"+strconv.Itoa(tick))
			}
		}
		return absent
	}
	var absent []string
	eventually(test, logsTimeout, "再開した後に、止めている間の行を含めて、欠けなくそろうこと", func() (bool, string, error) {
		absent = missing(logsOf(test, db, created.ID))
		return len(absent) == 0, "欠け: " + strings.Join(absent, ","), nil
	})
}

// bareLogPod は、実行基盤のラベルを付けずに(または間違えて付けて)、行を出し続ける Pod を作る(テストの最後に消す)。
func bareLogPod(test *testing.T, name string, labels map[string]string, line string) {
	test.Helper()
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", Labels: labels},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{
				Name: "main", Image: e2eImage, Command: []string{"sh", "-c", `while true; do echo "` + line + `"; sleep 1; done`},
			}},
			TerminationGracePeriodSeconds: new(int64),
		},
	}
	if _, err := env.kube.CoreV1().Pods("default").Create(test.Context(), pod, metav1.CreateOptions{}); err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() {
		// test.Context() は後片付けの前に取り消されるので、取り消しを引き継がない context で消す
		_ = env.kube.CoreV1().Pods("default").Delete(context.WithoutCancel(test.Context()), name, metav1.DeleteOptions{}) // 後片付けなので、失敗は見ない
	})
}

// TestLogs_IgnoresPodsWithoutPlatformLabels は、実行基盤のラベルの無い Pod、ID の形が違う Pod のログが入らず、
// 同じ時間に動く実行基盤の Workload のログは入ることを確かめる。
func TestLogs_IgnoresPodsWithoutPlatformLabels(test *testing.T) {
	test.Parallel()
	marker := randomHex(test, 6)
	bareLogPod(test, "other-"+marker, nil, "OTHER-"+marker)
	bareLogPod(test, "badlabel-"+marker, map[string]string{
		"app.kubernetes.io/managed-by": "runner", "launchs.org/tenant-id": "not-a-uuid",
		"launchs.org/workload-id": "not-a-uuid", "launchs.org/spec-version": "1",
	}, "BADLABEL-"+marker)
	bareLogPod(test, "nomark-"+marker, map[string]string{
		"launchs.org/tenant-id": "0192f3a0-0000-7000-8000-000000000001", "launchs.org/workload-id": "0192f3a0-0000-7000-8000-000000000002",
		"launchs.org/spec-version": "1",
	}, "NOMARK-"+marker)

	tenantRow := createReadyTenant(test, "e2e-logs-ignore", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("control", 1, map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", `while true; do echo "CONTROL-` + marker + `"; sleep 1; done`},
	}))
	waitRunning(test, created.ID, 1)
	db := openDatabase(test)
	// 対照の Workload の行が 5 行入るまで待つ。その間、ほかの Pod の行も同じ流れに乗っていたはずなので、入っていなければ捨てられた
	waitLogRows(test, db, created.ID, "対照の Workload の行が入ること", func(rows []logRow) bool { return len(rows) >= 5 })
	var strays int
	err := db.QueryRowContext(test.Context(), "SELECT count(*) FROM logs WHERE message IN ($1, $2, $3)",
		"OTHER-"+marker, "BADLABEL-"+marker, "NOMARK-"+marker).Scan(&strays)
	if err != nil {
		test.Fatal(err)
	}
	if strays != 0 {
		test.Errorf("実行基盤のラベルの無い Pod のログが %d 行入っています", strays)
	}
}

// TestLogs_IngestAuth は、鍵なし、違う鍵で logger に送ると 401、正しい鍵なら 200、読めない本文は 400 になることを確かめる。
func TestLogs_IngestAuth(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name          string
		authorization string
		body          string
		want          int
	}{
		{name: "鍵なしは 401", authorization: "", body: "[]", want: http.StatusUnauthorized},
		{name: "違う鍵は 401", authorization: "Bearer wrong-key-0000000000000000000000000000", body: "[]", want: http.StatusUnauthorized},
		{name: "方式が違えば 401", authorization: "Basic " + env.loggerKey, body: "[]", want: http.StatusUnauthorized},
		{name: "正しい鍵と空の配列は 200", authorization: "Bearer " + env.loggerKey, body: "[]", want: http.StatusOK},
		{name: "正しい鍵でも、配列でなければ 400", authorization: "Bearer " + env.loggerKey, body: `{"message":"x"}`, want: http.StatusBadRequest},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			httpRequest, err := http.NewRequestWithContext(test.Context(), http.MethodPost, env.loggerURL+"/ingest", strings.NewReader(testCase.body))
			if err != nil {
				test.Fatal(err)
			}
			if testCase.authorization != "" {
				httpRequest.Header.Set("Authorization", testCase.authorization)
			}
			response, err := httpClient.Do(httpRequest)
			if err != nil {
				test.Fatal(err)
			}
			_ = response.Body.Close() // 番号だけ見るので、閉じる失敗は見ない
			if response.StatusCode != testCase.want {
				test.Errorf("%d のはずが %d でした", testCase.want, response.StatusCode)
			}
		})
	}
}

// TestLogs_FluentBitPermissions は、Fluent Bit の ServiceAccount の権限が、dev-docs/rbac.md の表のとおり
// (pods と namespaces を読むだけ)であることを、kubectl auth can-i と同じ SubjectAccessReview で確かめる。
func TestLogs_FluentBitPermissions(test *testing.T) {
	test.Parallel()
	user := "system:serviceaccount:launchs-system:fluent-bit"
	cases := []struct {
		verb        string
		group       string
		resource    string
		subresource string
		want        bool
	}{
		{verb: "get", resource: "pods", want: true},
		{verb: "list", resource: "pods", want: true},
		{verb: "watch", resource: "pods", want: true},
		{verb: "get", resource: "namespaces", want: true},
		{verb: "list", resource: "namespaces", want: true},
		{verb: "watch", resource: "namespaces", want: true},
		{verb: "create", resource: "pods", want: false},
		{verb: "update", resource: "pods", want: false},
		{verb: "delete", resource: "pods", want: false},
		{verb: "get", resource: "pods", subresource: "log", want: false},
		{verb: "create", resource: "pods", subresource: "exec", want: false},
		{verb: "get", resource: "secrets", want: false},
		{verb: "list", resource: "secrets", want: false},
		{verb: "get", resource: "configmaps", want: false},
		{verb: "get", resource: "nodes", want: false},
		{verb: "create", group: "apps", resource: "deployments", want: false},
		{verb: "create", group: "rbac.authorization.k8s.io", resource: "clusterrolebindings", want: false},
		{verb: "get", resource: "events", want: false},
	}
	for _, testCase := range cases {
		name := testCase.verb + " " + testCase.resource
		if testCase.subresource != "" {
			name += "/" + testCase.subresource
		}
		test.Run(name, func(test *testing.T) {
			review := &authorizationv1.SubjectAccessReview{Spec: authorizationv1.SubjectAccessReviewSpec{
				User: user,
				ResourceAttributes: &authorizationv1.ResourceAttributes{
					Verb: testCase.verb, Group: testCase.group, Resource: testCase.resource, Subresource: testCase.subresource,
				},
			}}
			result, err := env.kube.AuthorizationV1().SubjectAccessReviews().Create(test.Context(), review, metav1.CreateOptions{})
			if err != nil {
				test.Fatal(err)
			}
			if result.Status.Allowed != testCase.want {
				test.Errorf("許可は %v のはずが %v でした(%s)", testCase.want, result.Status.Allowed, result.Status.Reason)
			}
		})
	}
}

// TestLogs_DeletedTenantLogsAreRemoved は、Tenant を消すと、その Tenant のログが消え、残っている Tenant のログは残ることを確かめる。
// 片付けの間隔は、検証用の環境では 5 秒(compose.k3s.yaml)。
func TestLogs_DeletedTenantLogsAreRemoved(test *testing.T) {
	test.Parallel()
	marker := randomHex(test, 6)
	script := `while true; do echo "PERSIST-` + marker + `"; sleep 1; done`
	staying := createReadyTenant(test, "e2e-logs-stay", nil)
	leaving := createReadyTenant(test, "e2e-logs-leave", nil)
	stayingWorkload := createWorkload(test, staying.ID, workloadBody("stay", 1, map[string]any{"command": []string{"sh"}, "args": []string{"-c", script}}))
	leavingWorkload := createWorkload(test, leaving.ID, workloadBody("leave", 1, map[string]any{"command": []string{"sh"}, "args": []string{"-c", script}}))
	waitRunning(test, stayingWorkload.ID, 1)
	waitRunning(test, leavingWorkload.ID, 1)
	db := openDatabase(test)
	waitLogRows(test, db, stayingWorkload.ID, "残す Tenant のログが入ること", func(rows []logRow) bool { return len(rows) >= 2 })
	waitLogRows(test, db, leavingWorkload.ID, "消す Tenant のログが入ること", func(rows []logRow) bool { return len(rows) >= 2 })

	response := send(test, request{method: http.MethodDelete, path: "/api/v1/tenants/" + leaving.ID})
	expectStatus(test, response, http.StatusAccepted)
	waitTenantGone(test, leaving.ID)
	eventually(test, 60*time.Second, "消した Tenant のログが消えること", func() (bool, string, error) {
		remaining := len(logsOf(test, db, leavingWorkload.ID))
		return remaining == 0, strconv.Itoa(remaining) + " 行", nil
	})
	if remaining := len(logsOf(test, db, stayingWorkload.ID)); remaining < 2 {
		test.Errorf("残っている Tenant のログが消えています: %d 行", remaining)
	}
}
