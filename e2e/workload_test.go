package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// deletedTimeout は、Workload を消した後、行が消え終わる(404 になる)のを待つ上限。
const deletedTimeout = 90 * time.Second

// registryDigestOf は、Docker Hub に、nginx のタグの digest と種類を問い合わせる(runner を通さず、E2E が自分で確かめる)。
// タグがマルチアーキテクチャのまとめ(index)を指していることと、その digest を、runner が保存した値と比べるため。
func registryDigestOf(ctx context.Context, test *testing.T, tag string) (digest, mediaType string) {
	test.Helper()
	tokenRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://auth.docker.io/token?service=registry.docker.io&scope=repository:library/nginx:pull", nil)
	if err != nil {
		test.Fatal(err)
	}
	tokenResponse, err := httpClient.Do(tokenRequest)
	if err != nil {
		test.Fatalf("Docker Hub の鍵を取れません: %v", err)
	}
	var token struct {
		Token string `json:"token"`
	}
	err = json.NewDecoder(tokenResponse.Body).Decode(&token)
	_ = tokenResponse.Body.Close() // 読み終えた後なので、閉じる失敗は見ない
	if err != nil {
		test.Fatal(err)
	}
	manifestRequest, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://registry-1.docker.io/v2/library/nginx/manifests/"+tag, nil)
	if err != nil {
		test.Fatal(err)
	}
	manifestRequest.Header.Set("Authorization", "Bearer "+token.Token)
	manifestRequest.Header.Set("Accept", "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, "+
		"application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json")
	manifestResponse, err := httpClient.Do(manifestRequest)
	if err != nil {
		test.Fatalf("Docker Hub に問い合わせられません: %v", err)
	}
	_ = manifestResponse.Body.Close() // 本文は読まないので、閉じる失敗は見ない
	return manifestResponse.Header.Get("Docker-Content-Digest"), manifestResponse.Header.Get("Content-Type")
}

// TestWorkload_RejectsInvalid は、上限を超える値、無いイメージ、不正な name、大きすぎる Spec は 400、数の上限は 409 になることを確かめる。
func TestWorkload_RejectsInvalid(test *testing.T) {
	test.Parallel()
	created := createTenant(test, map[string]any{"name": "e2e-wl-invalid", "quota": map[string]any{"workloads": 1}})
	path := "/api/v1/tenants/" + created.ID + "/workloads"

	cases := []struct {
		name      string
		body      map[string]any
		wantCode  string
		wantField string
	}{
		{"count が上限(100)を超える", workloadBody("over-count", 101, nil), "invalid_request", "count"},
		{"cpu_millis が上限(4000)を超える", workloadBody("over-cpu", 0, map[string]any{"resources": map[string]any{"cpu_millis": 4001}}), "invalid_request", "spec.resources.cpu_millis"},
		{"memory_mib が上限(8192)を超える", workloadBody("over-mem", 0, map[string]any{"resources": map[string]any{"memory_mib": 8193}}), "invalid_request", "spec.resources.memory_mib"},
		{"name が DNS の制約に合わない", workloadBody("Bad_Name", 0, nil), "invalid_request", "name"},
		{"無いイメージ", workloadBody("no-image", 0, map[string]any{"image": "docker.io/library/launchs-e2e-no-such-image:none"}), "image_not_found", ""},
		{"files が 1MiB を超える(env の1つは 131071 バイトまでなので、files で試す)", workloadBody("too-large", 0, map[string]any{
			"files": []map[string]any{{"path": "/big.txt", "content": strings.Repeat("a", 1<<20+1)}}}), "spec_too_large", ""},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			response := send(test, request{method: http.MethodPost, path: path, body: testCase.body})
			body := expectError(test, response, http.StatusBadRequest, testCase.wantCode)
			if testCase.wantField != "" && (len(body.Error.Details) == 0 || body.Error.Details[0].Field != testCase.wantField) {
				test.Errorf("details に %s が入るはずが %+v でした", testCase.wantField, body.Error.Details)
			}
		})
	}

	// Tenant の Workload の数の上限(1)。1つ目は作れ、2つ目は 409 quota_exceeded
	createWorkload(test, created.ID, workloadBody("first", 0, nil))
	response := send(test, request{method: http.MethodPost, path: path, body: workloadBody("second", 0, nil)})
	expectError(test, response, http.StatusConflict, "quota_exceeded")
}

// TestWorkload_Lifecycle は、nginx を 2 台で動かし、状態、digest、Service、Instance、名前の重複、削除までの流れを確かめる。
func TestWorkload_Lifecycle(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-wl-lifecycle", nil)
	port := []map[string]any{{"name": "http", "port": 80, "protocol": "http"}}
	// 秘密でない env と秘密の env を持たせる。消えるとき、ConfigMap と Secret が実際にあり、実際に消えることを確かめるため
	created := createWorkload(test, tenantRow.ID, workloadBody("web", 2, map[string]any{"ports": port, "env": []map[string]any{
		{"name": "PLAIN", "value": "plain"}, {"name": "HIDDEN", "value": "hidden", "secret": true},
	}}))
	if created.Status != "progressing" || created.Count == nil || *created.Count != 2 {
		test.Fatalf("作った直後は progressing のはずが %+v でした", created)
	}
	if created.InternalAddress == nil || *created.InternalAddress != "web.t-"+tenantRow.ID+".svc.cluster.local" {
		test.Errorf("ポートがあれば internal_address が入るはずが %v でした", created.InternalAddress)
	}

	running := waitRunning(test, created.ID, 2)
	if running.ObservedSpecVersion == nil || *running.ObservedSpecVersion != 1 || len(running.Reasons) != 0 {
		test.Errorf("observed_spec_version が 1 で理由は無いはずが %+v でした", running)
	}
	assertDigest(test, tenantRow.ID, created.ID)
	assertInstances(test, created.ID, 2)
	namespace := "t-" + tenantRow.ID
	if _, err := env.kube.CoreV1().Services(namespace).Get(test.Context(), "web", metav1.GetOptions{}); err != nil {
		test.Errorf("ポートがあれば Service があるはずが %v でした", err)
	}

	// 名前の重複は 409。削除中の名前が 409 になることは、TestWorkload_NameInDeletion で確かめる
	response := send(test, request{method: http.MethodPost, path: "/api/v1/tenants/" + tenantRow.ID + "/workloads", body: workloadBody("web", 0, nil)})
	expectError(test, response, http.StatusConflict, "name_taken")

	// 消す前に、ConfigMap と Secret が実際にある(無ければ、消えたことを確かめたことにならない)
	assertOwnedConfigCount(test, namespace, 1)
	deleteWorkload(test, created.ID)
	waitWorkloadGone(test, created.ID)
	assertWorkloadObjectsGone(test, namespace, "web")
	if pods := podsOf(test, tenantRow.ID, created.ID); len(pods) != 0 {
		test.Errorf("消え終わった後は Pod が 0 個のはずが %d 個でした", len(pods))
	}
	response = send(test, request{method: http.MethodDelete, path: "/api/v1/workloads/" + created.ID})
	expectError(test, response, http.StatusNotFound, "not_found")
	recreated := createWorkload(test, tenantRow.ID, workloadBody("web", 0, nil))
	if recreated.ID == created.ID {
		test.Error("作り直すと別の ID のはずです")
	}
}

// assertOwnedConfigCount は、実行基盤が作った ConfigMap と Secret が、それぞれ want 個あることを確かめる。
func assertOwnedConfigCount(test *testing.T, namespace string, want int) {
	test.Helper()
	options := metav1.ListOptions{LabelSelector: "app.kubernetes.io/managed-by=runner"}
	configMaps, err := env.kube.CoreV1().ConfigMaps(namespace).List(test.Context(), options)
	if err != nil || len(configMaps.Items) != want {
		test.Errorf("ConfigMap が %d 個のはずが %d 個、%v でした", want, len(configMaps.Items), err)
	}
	secrets, err := env.kube.CoreV1().Secrets(namespace).List(test.Context(), options)
	if err != nil || len(secrets.Items) != want {
		test.Errorf("Secret が %d 個のはずが %d 個、%v でした", want, len(secrets.Items), err)
	}
}

// slowStopScript は、止める合図(SIGTERM)を受けてから、8 秒かけて終わる sh のスクリプト。
// 消している途中の時間を、確実に数秒つくるため。READY は、合図を受ける準備ができたことを示す。
const slowStopScript = `trap 'sleep 8; exit 0' TERM; echo READY; while true; do sleep 1; done`

// TestWorkload_NameInDeletion は、削除中の Workload と同じ name では、作れない(409)ことを確かめる。
// タグを digest に直すのは Docker Hub への問い合わせなので、digest で指定して揺らぎをなくし、
// 止まるのに数秒かかる Workload にして、409 を確かめる間、確実に「削除中」にしておく。
func TestWorkload_NameInDeletion(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-wl-indeletion", nil)
	digest, _ := registryDigestOf(test.Context(), test, strings.TrimPrefix(e2eImage, "nginx:"))
	created := createWorkload(test, tenantRow.ID, workloadBody("slow", 1, map[string]any{
		"image":   "docker.io/library/nginx@" + digest,
		"command": []string{"sh"}, "args": []string{"-c", slowStopScript},
	}))
	waitRunning(test, created.ID, 1)
	waitLogs(test, tenantRow.ID, created.ID, "READY", 60*time.Second)

	deleteWorkload(test, created.ID)
	path := "/api/v1/tenants/" + tenantRow.ID + "/workloads"
	response := send(test, request{method: http.MethodPost, path: path, body: workloadBody("slow", 0, nil)})
	expectError(test, response, http.StatusConflict, "name_taken")
	if getWorkload(test, created.ID).Status != "deleting" {
		test.Error("409 を確かめた間も、まだ deleting のはずです(止まるのに数秒かかるため)")
	}
	waitWorkloadGone(test, created.ID)
	if recreated := createWorkload(test, tenantRow.ID, workloadBody("slow", 0, nil)); recreated.ID == created.ID {
		test.Error("消え終わった後は、別の ID で作れるはずです")
	}
}

// assertDigest は、Spec の image_digest が、レジストリのタグの index の digest で、Pod がその digest で動いていることを確かめる。
func assertDigest(test *testing.T, tenantID, workloadID string) {
	test.Helper()
	saved := getSpec(test, workloadID, 1)
	digest, mediaType := registryDigestOf(test.Context(), test, strings.TrimPrefix(e2eImage, "nginx:"))
	if !strings.Contains(mediaType, "index") && !strings.Contains(mediaType, "manifest.list") {
		test.Fatalf("タグはマルチアーキテクチャのまとめ(index)を指すはずが %q でした", mediaType)
	}
	if want := "docker.io/library/nginx@" + digest; saved.ImageDigest != want {
		test.Errorf("image_digest は index の digest(%s)のはずが %s でした", want, saved.ImageDigest)
	}
	pods := podsOf(test, tenantID, workloadID)
	if len(pods) == 0 {
		test.Fatal("Pod があるはずです")
	}
	for _, pod := range pods {
		if pod.Spec.Containers[0].Image != saved.ImageDigest {
			test.Errorf("Pod のイメージが %s のはずが %s でした", saved.ImageDigest, pod.Spec.Containers[0].Image)
		}
	}
}

// assertInstances は、Instance の一覧に、動いている Pod が、版つきで出ることを確かめる。
func assertInstances(test *testing.T, workloadID string, want int) {
	test.Helper()
	items := listInstances(test, workloadID)
	if len(items) != want {
		test.Fatalf("Instance が %d 個のはずが %+v でした", want, items)
	}
	for _, item := range items {
		if item.SpecVersion != 1 || item.State != "running" || item.ID == "" {
			test.Errorf("版 1 で running のはずが %+v でした", item)
		}
	}
}

// waitWorkloadGone は、Workload が 404 になる(行が消える)のを待つ。
func waitWorkloadGone(test *testing.T, id string) {
	test.Helper()
	eventually(test, deletedTimeout, "Workload が消えること", func() (bool, string, error) {
		response := send(test, request{method: http.MethodGet, path: "/api/v1/workloads/" + id})
		if response.status == http.StatusNotFound {
			return true, "", nil
		}
		return false, string(response.body), nil
	})
}

// assertWorkloadObjectsGone は、Deployment、Service、ConfigMap、Secret が、namespace に残っていないことを確かめる。
func assertWorkloadObjectsGone(test *testing.T, namespace, name string) {
	test.Helper()
	ctx := test.Context()
	if _, err := env.kube.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		test.Errorf("Deployment が消えているはずが %v でした", err)
	}
	if _, err := env.kube.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		test.Errorf("Service が消えているはずが %v でした", err)
	}
	configMaps, err := env.kube.CoreV1().ConfigMaps(namespace).List(ctx, metav1.ListOptions{LabelSelector: "app.kubernetes.io/managed-by=runner"})
	if err != nil || len(configMaps.Items) != 0 {
		test.Errorf("ConfigMap が消えているはずが %d 個、%v でした", len(configMaps.Items), err)
	}
	secrets, err := env.kube.CoreV1().Secrets(namespace).List(ctx, metav1.ListOptions{LabelSelector: "app.kubernetes.io/managed-by=runner"})
	if err != nil || len(secrets.Items) != 0 {
		test.Errorf("Secret が消えているはずが %d 個、%v でした", len(secrets.Items), err)
	}
}

// TestWorkload_Scale は、count 0 で作ると stopped から始まり、台数を変えると増減し、0 で stopped に戻ることを確かめる。
// ポートが無い Workload なので、Service が作られないことも確かめる。
func TestWorkload_Scale(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-wl-scale", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("idle", 0, nil))
	if created.Status != "stopped" || created.InternalAddress != nil {
		test.Fatalf("count 0 は stopped から始まり、ポートが無いので internal_address は null のはずが %+v でした", created)
	}
	// 反映の後も stopped で、反映済みの版が今の版になる(古い版の Instance がもう無いので、反映は終わっている)
	waitWorkload(test, created.ID, "反映済みの版が 1 になること", 60*time.Second, func(current workload) bool {
		return current.ObservedSpecVersion != nil && *current.ObservedSpecVersion == 1 && current.Status == "stopped"
	})
	namespace := "t-" + tenantRow.ID
	// Deployment は、watcher が stopped と書いた後(Pod が無いので stopped と判断できる)に、reconciler が作ることもある。待つ
	eventually(test, 60*time.Second, "replicas 0 でハッシュ付きの Deployment ができること", func() (bool, string, error) {
		deployment, err := env.kube.AppsV1().Deployments(namespace).Get(test.Context(), "idle", metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return false, "Deployment がまだありません", nil
		}
		if err != nil {
			return false, "", err
		}
		return *deployment.Spec.Replicas == 0 && deployment.Annotations["launchs.org/manifest-hash"] != "", "ハッシュがまだありません", nil
	})
	if _, err := env.kube.CoreV1().Services(namespace).Get(test.Context(), "idle", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		test.Errorf("ポートが無ければ Service を作らないはずが %v でした", err)
	}

	// 増やす。変えた直後に古い stopped が返らず、そろうと running
	if scaled := scaleWorkload(test, created.ID, 2); scaled.Status != "progressing" {
		test.Errorf("変えた直後は progressing のはずが %s でした", scaled.Status)
	}
	waitRunning(test, created.ID, 2)
	assertScaledTo(test, namespace, "idle", 2)

	// 減らす
	scaleWorkload(test, created.ID, 1)
	waitRunning(test, created.ID, 1)

	// 0 に戻すと stopped。Pod が消え終わってから(消えている途中は progressing)
	if scaled := scaleWorkload(test, created.ID, 0); scaled.Status != "progressing" {
		test.Errorf("変えた直後は progressing のはずが %s でした", scaled.Status)
	}
	stopped := waitWorkload(test, created.ID, "stopped に戻ること", 90*time.Second, func(current workload) bool { return current.Status == "stopped" })
	// 終わった(Succeeded か Failed の)Pod は、消える途中でまだ残っていてもよい。動いている Pod が無いことを確かめる
	if live := livePods(test, tenantRow.ID, created.ID); stopped.ReadyCount != 0 || len(live) != 0 {
		test.Errorf("stopped のときは動いている Pod が残っていないはずが %+v、%d 個でした", stopped, len(live))
	}
}

// assertScaledTo は、Deployment の replicas が count になっていることを確かめる。
func assertScaledTo(test *testing.T, namespace, name string, count int32) {
	test.Helper()
	var deployment *appsv1.Deployment
	deployment, err := env.kube.AppsV1().Deployments(namespace).Get(test.Context(), name, metav1.GetOptions{})
	if err != nil || *deployment.Spec.Replicas != count {
		test.Errorf("Deployment の replicas が %d のはずが %v、%v でした", count, deployment, err)
	}
}

// livePods は、Workload の Pod のうち、終わっていない(Succeeded でも Failed でもない)ものを返す。
// 止めた Pod は、プロセスが終わっても、消え終わるまでしばらく残るので、数えない。
func livePods(test *testing.T, tenantID, workloadID string) []corev1.Pod {
	test.Helper()
	var live []corev1.Pod
	for _, pod := range podsOf(test, tenantID, workloadID) {
		if pod.Status.Phase != corev1.PodSucceeded && pod.Status.Phase != corev1.PodFailed {
			live = append(live, pod)
		}
	}
	return live
}
