package e2e

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// 秘密の値と、そうでない値。ログと API の応答と DB と Kubernetes のどこに出るかを、それぞれ確かめる。
const (
	plainEnvValue  = "plain-env-value-e2e"
	secretEnvValue = "secret-env-value-e2e-7c1f"
	plainFileBody  = "plain-file-body-e2e"
	secretFileBody = "secret-file-body-e2e-9a3d"
	// literalArg は、$(NAME) を含む args。実行基盤が $$ にして渡すので、Kubernetes に展開されず、そのままコンテナに届く
	literalArg = "$(PLAIN_VAR)"
)

// contentScript は、env と files と args を標準出力に出し、動き続ける sh のスクリプト。
// 最後に MARK を出すので、それまでが読めたことが分かる。
const contentScript = `echo "PLAIN_VAR=$PLAIN_VAR"; echo "SECRET_VAR=$SECRET_VAR"; echo "PLAIN_FILE=$(cat /etc/e2e/plain.txt)"; ` +
	`echo "SECRET_FILE=$(cat /etc/e2e/secret.txt)"; echo 'LITERAL=` + literalArg + `'; echo "ARG1=$1"; echo MARK; sleep 3600`

// TestWorkload_EnvAndFiles は、env と files が、秘密の値も含めてコンテナに届き、$(NAME) を含む args がそのまま届くことと、
// 秘密の値が API の応答と DB に平文で無く、Kubernetes では Secret にだけ入っていることを確かめる。
func TestWorkload_EnvAndFiles(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-wl-content", nil)
	body := workloadBody("content", 1, map[string]any{
		"command": []string{"sh"},
		"args":    []string{"-c", contentScript, "sh", "arg-" + literalArg},
		"env": []map[string]any{
			{"name": "PLAIN_VAR", "value": plainEnvValue},
			{"name": "SECRET_VAR", "value": secretEnvValue, "secret": true},
		},
		"files": []map[string]any{
			{"path": "/etc/e2e/plain.txt", "content": plainFileBody},
			{"path": "/etc/e2e/secret.txt", "content": secretFileBody, "secret": true},
		},
	})
	response := send(test, request{method: http.MethodPost, path: "/api/v1/tenants/" + tenantRow.ID + "/workloads", body: body})
	expectStatus(test, response, http.StatusAccepted)
	created := decodeWorkload(test, response)
	assertNoSecret(test, "作成の応答", response.body)

	waitRunning(test, created.ID, 1)
	logs := waitLogs(test, tenantRow.ID, created.ID, "MARK", 60*time.Second)
	for _, want := range []string{
		"PLAIN_VAR=" + plainEnvValue, "SECRET_VAR=" + secretEnvValue, "PLAIN_FILE=" + plainFileBody, "SECRET_FILE=" + secretFileBody,
		"LITERAL=" + literalArg, "ARG1=arg-" + literalArg,
	} {
		if !strings.Contains(logs, want) {
			test.Errorf("コンテナに %q が届くはずが、ログは次のとおりでした:\n%s", want, logs)
		}
	}

	// 応答に秘密の値が無い(取得、Spec、Spec の一覧)。secret: true と name だけが返る
	for _, path := range []string{"/api/v1/workloads/" + created.ID, "/api/v1/workloads/" + created.ID + "/specs/1", "/api/v1/workloads/" + created.ID + "/specs"} {
		got := send(test, request{method: http.MethodGet, path: path})
		// 応答が 200 で、中身がある(エラーや空の応答は「秘密の値が無い」を満たしてしまうので、先に確かめる)
		expectStatus(test, got, http.StatusOK)
		assertNoSecret(test, path, got.body)
	}
	assertSpecListHasOne(test, created.ID)
	assertSecretOnlyMarked(test, created.ID)
	assertStoredSafely(test, created.ID)
	assertKubernetesStorage(test, "t-"+tenantRow.ID, "content")
}

// TestWorkload_ScaleUpFromZeroContent は、env と files を持つ Workload を 0 台で作り、台数を増やすと、
// 設定の無い Pod が起動に失敗せず(増やす前に ConfigMap と Secret を作る)、中身が、秘密の値も含めて届くことを確かめる。
func TestWorkload_ScaleUpFromZeroContent(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-wl-zero-content", nil)
	body := workloadBody("zero", 0, map[string]any{
		"command": []string{"sh"},
		"args":    []string{"-c", contentScript, "sh", "arg-" + literalArg},
		"env": []map[string]any{
			{"name": "PLAIN_VAR", "value": plainEnvValue},
			{"name": "SECRET_VAR", "value": secretEnvValue, "secret": true},
		},
		"files": []map[string]any{
			{"path": "/etc/e2e/plain.txt", "content": plainFileBody},
			{"path": "/etc/e2e/secret.txt", "content": secretFileBody, "secret": true},
		},
	})
	created := createWorkload(test, tenantRow.ID, body)
	waitWorkload(test, created.ID, "stopped", 60*time.Second, func(current workload) bool { return current.Status == "stopped" })
	scaleWorkload(test, created.ID, 1)
	waitRunning(test, created.ID, 1)
	logs := waitLogs(test, tenantRow.ID, created.ID, "MARK", 60*time.Second)
	for _, want := range []string{"PLAIN_VAR=" + plainEnvValue, "SECRET_VAR=" + secretEnvValue, "PLAIN_FILE=" + plainFileBody, "SECRET_FILE=" + secretFileBody} {
		if !strings.Contains(logs, want) {
			test.Errorf("0 台から増やしても %q が届くはずが、ログは次のとおりでした:\n%s", want, logs)
		}
	}
}

// assertSpecListHasOne は、Spec の一覧に、版 1 の1件だけが入っていることを確かめる。
func assertSpecListHasOne(test *testing.T, workloadID string) {
	test.Helper()
	response := send(test, request{method: http.MethodGet, path: "/api/v1/workloads/" + workloadID + "/specs"})
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(response.body, &page); err != nil || len(page.Items) != 1 {
		test.Fatalf("Spec の一覧は 1 件のはずが %d 件、%v でした: %s", len(page.Items), err, response.body)
	}
}

// assertNoSecret は、本文に、秘密の値が無いことを確かめる。
func assertNoSecret(test *testing.T, where string, body []byte) {
	test.Helper()
	for _, value := range []string{secretEnvValue, secretFileBody} {
		if strings.Contains(string(body), value) {
			test.Errorf("%s に秘密の値が出ています: %s", where, body)
		}
	}
}

// assertSecretOnlyMarked は、Spec の応答で、秘密の項目が secret: true と name(か path)だけで、value と content の項目が無いことを確かめる。
func assertSecretOnlyMarked(test *testing.T, workloadID string) {
	test.Helper()
	response := send(test, request{method: http.MethodGet, path: "/api/v1/workloads/" + workloadID + "/specs/1"})
	var body struct {
		Env   []map[string]any `json:"env"`
		Files []map[string]any `json:"files"`
	}
	if err := json.Unmarshal(response.body, &body); err != nil {
		test.Fatal(err)
	}
	for _, item := range append(body.Env, body.Files...) {
		_, hasValue := item["value"]
		_, hasContent := item["content"]
		if item["secret"] == true && (hasValue || hasContent) {
			test.Errorf("秘密の項目に value と content の項目が無いはずが %v でした", item)
		}
		if item["secret"] != true && !hasValue && !hasContent {
			test.Errorf("秘密でない項目は値を返すはずが %v でした", item)
		}
	}
}

// assertStoredSafely は、DB の specs に、秘密の値が平文で入っておらず、秘密でない値は入っていることを確かめる。
func assertStoredSafely(test *testing.T, workloadID string) {
	test.Helper()
	db, err := sql.Open("pgx", env.databaseURL)
	if err != nil {
		test.Fatal(err)
	}
	defer func() {
		// 確かめた後の片付けなので、閉じる失敗は見ない
		_ = db.Close()
	}()
	var stored string
	err = db.QueryRowContext(test.Context(), `SELECT env::text || files::text FROM specs WHERE workload_id = $1 AND version = 1`, workloadID).Scan(&stored)
	if err != nil {
		test.Fatal(err)
	}
	if strings.Contains(stored, secretEnvValue) || strings.Contains(stored, secretFileBody) {
		test.Errorf("DB に秘密の値が平文で入っています: %s", stored)
	}
	if !strings.Contains(stored, plainEnvValue) || !strings.Contains(stored, "ciphertext") {
		test.Errorf("秘密でない値は平文で、秘密の値は暗号文で入るはずが %s でした", stored)
	}
}

// assertKubernetesStorage は、Kubernetes で、秘密の値が Secret にだけあり、ConfigMap と Deployment に無いことを確かめる。
func assertKubernetesStorage(test *testing.T, namespace, name string) {
	test.Helper()
	ctx := test.Context()
	secrets, err := env.kube.CoreV1().Secrets(namespace).List(ctx, metav1.ListOptions{LabelSelector: "app.kubernetes.io/managed-by=runner"})
	if err != nil || len(secrets.Items) != 1 {
		test.Fatalf("Secret が 1 つのはずが %d 個、%v でした", len(secrets.Items), err)
	}
	data := secrets.Items[0].Data
	if string(data["env-1"]) != secretEnvValue || string(data["file-1"]) != secretFileBody || len(data) != 2 {
		test.Errorf("Secret に秘密の env と file だけが入るはずが %d 項目でした", len(data))
	}
	if secrets.Items[0].Immutable == nil || !*secrets.Items[0].Immutable {
		test.Error("Secret は immutable のはずです")
	}
	wantName := assertConfigName(test, namespace, name, secrets.Items[0].Name)
	configMap, err := env.kube.CoreV1().ConfigMaps(namespace).Get(ctx, wantName, metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	if configMap.Data["env-0"] != plainEnvValue || configMap.Data["file-0"] != plainFileBody || len(configMap.Data) != 2 || configMap.Immutable == nil || !*configMap.Immutable {
		test.Errorf("ConfigMap に秘密でないものだけが入り、immutable のはずが %v でした", configMap.Data)
	}
	assertDeploymentHoldsNoValues(test, namespace, name, configMap)
}

// assertConfigName は、Secret の名前が <name>-v<版>-<持ち主の Deployment の UID の先頭 8 文字>-<Spec の行の指紋の 8 桁の 16 進数> であることを確かめ、その名前を返す。
// 指紋の値は、暗号文と作った時刻から決まるので、形だけを確かめる(値の決まり方は reconciler の単体テストで確かめている)。
func assertConfigName(test *testing.T, namespace, name, secretName string) string {
	test.Helper()
	owner, err := env.kube.AppsV1().Deployments(namespace).Get(test.Context(), name, metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	prefix := name + "-v1-" + string(owner.UID)[:8] + "-"
	if !regexp.MustCompile("^" + regexp.QuoteMeta(prefix) + "[0-9a-f]{8}$").MatchString(secretName) {
		test.Errorf("Secret の名前が %s と 8 桁の 16 進数のはずが %s でした", prefix, secretName)
	}
	return secretName
}

// assertDeploymentHoldsNoValues は、Deployment に値が直接書かれておらず、ConfigMap の持ち主が Deployment であることを確かめる。
func assertDeploymentHoldsNoValues(test *testing.T, namespace, name string, configMap *corev1.ConfigMap) {
	test.Helper()
	deployment, err := env.kube.AppsV1().Deployments(namespace).Get(test.Context(), name, metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	encoded, err := json.Marshal(deployment)
	if err != nil {
		test.Fatal(err)
	}
	if strings.Contains(string(encoded), secretEnvValue) || strings.Contains(string(encoded), secretFileBody) || strings.Contains(string(encoded), plainEnvValue) {
		test.Error("Deployment に値を直接書かない決まりです(参照だけ)")
	}
	if owner := configMap.OwnerReferences; len(owner) != 1 || owner[0].Kind != "Deployment" || owner[0].UID != deployment.UID || !*owner[0].BlockOwnerDeletion {
		test.Errorf("ConfigMap の持ち主は Deployment のはずが %+v でした", owner)
	}
}
