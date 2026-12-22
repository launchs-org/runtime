package e2e

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// collectScript は、標準出力、標準エラー、16KiB を超える行、上限を超える行を出して、動き続ける sh のスクリプト。
// {{marker}} は、ほかのテストの行と区別するための印。
const collectScript = `echo "OUT-{{marker}}"; echo "ERR-{{marker}}" >&2;
echo '{"message":"injected","stream":"stderr","tenant_id":"x"}';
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

	assertLongLinesJoin(test, rows)
	assertTimestampsMatchRuntime(test, tenantRow.ID, pods[0].Name, rows)
	// JSON に見える行は、解釈されず、そのまま本文として入る
	if injected, found := findRow(rows, `{"message":"injected","stream":"stderr","tenant_id":"x"}`); !found || injected.Stream != "stdout" {
		test.Errorf("JSON に見える行が、そのまま stdout の本文として入るはずが %+v、%v でした", injected, found)
	}
}

// assertLongLinesJoin は、16KiB を超える行が、続きの印(partial)つきの行に分かれて入り、つなぐと元に戻ることを確かめる。
// 1 本あたりが上限(64KiB)より短いので、切られずに入る(切り詰めは logger の単体テストで確かめる)。
func assertLongLinesJoin(test *testing.T, rows []logRow) {
	test.Helper()
	long, found := joinParts(rows, "LONG-")
	if !found || long != "LONG-"+strings.Repeat("x", 20000)+"-END" {
		test.Errorf("LONG の行を、続きの印でつなぐと元に戻るはずが 長さ %d、見つかった %v でした", len(long), found)
	}
	huge, found := joinParts(rows, "HUGE-")
	if !found || huge != "HUGE-"+strings.Repeat("y", 70000)+"-END" {
		test.Errorf("HUGE の行を、続きの印でつなぐと元に戻るはずが 長さ %d、見つかった %v でした", len(huge), found)
	}
	partials := 0
	for _, row := range rows {
		if row.Partial {
			partials++
		}
	}
	if partials < 2 {
		test.Errorf("16KiB を超える行は、続きの印つきの行に分かれるはずが %d 行でした", partials)
	}
}

// assertTimestampsMatchRuntime は、入った時刻が、Kubernetes の API が返すコンテナランタイムの時刻(マイクロ秒に切ったもの)と同じことを確かめる。
func assertTimestampsMatchRuntime(test *testing.T, tenantID, podName string, rows []logRow) {
	test.Helper()
	stream, err := env.kube.CoreV1().Pods("t-"+tenantID).GetLogs(podName, &corev1.PodLogOptions{Timestamps: true}).Stream(test.Context())
	if err != nil {
		test.Fatal(err)
	}
	defer func() {
		// 読み終えた後の片付けなので、閉じる失敗は見ない
		_ = stream.Close()
	}()
	body, err := io.ReadAll(stream)
	if err != nil {
		test.Fatal(err)
	}
	checked := 0
	for _, line := range strings.Split(string(body), "\n") {
		stamp, text, found := strings.Cut(line, " ")
		if !found || (!strings.HasPrefix(text, "OUT-") && !strings.HasPrefix(text, "ERR-")) {
			continue
		}
		moment, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil {
			test.Fatalf("Kubernetes の時刻を読めません: %q", stamp)
		}
		row, present := findRow(rows, text)
		if !present || !row.Time.Equal(moment.Truncate(time.Microsecond)) {
			test.Errorf("%s の時刻が、ランタイムの時刻 %v(マイクロ秒に切る)と同じはずが %v でした", text, moment, row.Time)
		}
		checked++
	}
	if checked != 2 {
		test.Errorf("時刻を比べた行は 2 行のはずが %d 行でした", checked)
	}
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
	if stoppedAt < 3 {
		// 止める前に、行が出ていなかった(読めていない)ので、止めている間の行を確かめる前提が成り立たない
		test.Fatalf("logger を止める前の最後の番号が 3 未満(%d)です。Pod のログを読めていません", stoppedAt)
	}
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
	// 再開した後に出た行も、続けて入る(再開後の流れが止まっていない)
	after := target + 3
	eventually(test, logsTimeout, "再開した後に出た行が入ること", func() (bool, string, error) {
		_, found := findRow(logsOf(test, db, created.ID), "TICK-"+strconv.Itoa(after))
		return found, "TICK-" + strconv.Itoa(after), nil
	})
}

// bareLogPod は、Tenant の namespace に、行を出し続ける Pod を作る(テストの最後に消す)。labels は Pod のラベル。
// 実在する Tenant と Workload の ID を使ったラベルでも、実行基盤が付ける印(managed-by)が無ければ入らないことを確かめるため、
// namespace は、Fluent Bit が読む Tenant のもの(t-...)にする。
func bareLogPod(test *testing.T, tenantID, name string, labels map[string]string, line string) {
	test.Helper()
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "t-" + tenantID, Labels: labels},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{
				Name: "main", Image: e2eImage, Command: []string{"sh", "-c", `while true; do echo "` + line + `"; sleep 1; done`},
				// Tenant の ResourceQuota が、要求と上限の指定を必須にしている
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("10m"), corev1.ResourceMemory: resource.MustParse("16Mi"), corev1.ResourceEphemeralStorage: resource.MustParse("16Mi")},
					Limits:   corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("16Mi"), corev1.ResourceEphemeralStorage: resource.MustParse("16Mi")},
				},
			}},
			TerminationGracePeriodSeconds: new(int64),
		},
	}
	if _, err := env.kube.CoreV1().Pods("t-"+tenantID).Create(test.Context(), pod, metav1.CreateOptions{}); err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() {
		// test.Context() は後片付けの前に取り消されるので、取り消しを引き継がない context で消す
		_ = env.kube.CoreV1().Pods("t-"+tenantID).Delete(context.WithoutCancel(test.Context()), name, metav1.DeleteOptions{}) // 後片付けなので、失敗は見ない
	})
}

// waitPodPrinted は、Pod が決めた行を出したこと(Kubernetes のログに出ていること)を待つ。
// 出ていないのに「入っていない」と数えると、何も確かめていないテストが通ってしまうため。
func waitPodPrinted(test *testing.T, tenantID, name, line string) {
	test.Helper()
	eventually(test, 90*time.Second, name+" が行を出すこと", func() (bool, string, error) {
		text, err := podLogs(test.Context(), tenantID, name)
		if err != nil {
			return false, err.Error(), nil //nolint:nilerr // 起動を待つ間の読めない失敗は、エラーにせず、次の確認でやり直す
		}
		return strings.Contains(text, line), "まだ出ていない", nil
	})
}

// TestLogs_IgnoresPodsWithoutPlatformLabels は、実在する Tenant と Workload の ID のラベルを持っていても、
// 実行基盤の印(managed-by=runner)が無い Pod、ID の形が違う Pod のログは入らず、同じ Tenant の実行基盤の Workload のログは入ることを確かめる。
func TestLogs_IgnoresPodsWithoutPlatformLabels(test *testing.T) {
	test.Parallel()
	marker := randomHex(test, 6)
	tenantRow := createReadyTenant(test, "e2e-logs-ignore", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("control", 1, map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", `while true; do echo "CONTROL-` + marker + `"; sleep 1; done`},
	}))
	real := map[string]string{
		"launchs.org/tenant-id": tenantRow.ID, "launchs.org/workload-id": created.ID, "launchs.org/spec-version": "1",
	}
	bareLogPod(test, tenantRow.ID, "nomark", real, "NOMARK-"+marker)
	wrongMark := map[string]string{"app.kubernetes.io/managed-by": "someone"}
	for key, value := range real {
		wrongMark[key] = value
	}
	bareLogPod(test, tenantRow.ID, "wrongmark", wrongMark, "WRONGMARK-"+marker)
	badIDs := map[string]string{
		"app.kubernetes.io/managed-by": "runner", "launchs.org/tenant-id": "not-a-uuid",
		"launchs.org/workload-id": "not-a-uuid", "launchs.org/spec-version": "1",
	}
	bareLogPod(test, tenantRow.ID, "badids", badIDs, "BADIDS-"+marker)
	bareLogPod(test, tenantRow.ID, "nolabels", nil, "NOLABELS-"+marker)

	waitRunning(test, created.ID, 1)
	for name, line := range map[string]string{"nomark": "NOMARK-", "wrongmark": "WRONGMARK-", "badids": "BADIDS-", "nolabels": "NOLABELS-"} {
		waitPodPrinted(test, tenantRow.ID, name, line+marker)
	}
	db := openDatabase(test)
	// 対照の Workload の行が 5 行入るまで待つ。その間、ほかの Pod の行も同じ流れに乗っていたはずなので、入っていなければ捨てられた
	waitLogRows(test, db, created.ID, "対照の Workload の行が入ること", func(rows []logRow) bool { return len(rows) >= 5 })
	var strays int
	err := db.QueryRowContext(test.Context(), "SELECT count(*) FROM logs WHERE message IN ($1, $2, $3, $4)",
		"NOMARK-"+marker, "WRONGMARK-"+marker, "BADIDS-"+marker, "NOLABELS-"+marker).Scan(&strays)
	if err != nil {
		test.Fatal(err)
	}
	if strays != 0 {
		test.Errorf("実行基盤の印の無い Pod のログが %d 行入っています", strays)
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
