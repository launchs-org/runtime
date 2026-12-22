package e2e

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// versionScript は、env を標準出力に出して、動き続ける sh のスクリプト。どの中身で動いているかを、ログで見分けるため。
const versionScript = `echo "CONTENT LABEL=$LABEL SECRET=$SECRET"; echo MARK; sleep 3600`

// versionFields は、versionScript で動かす Spec の項目を作る。
func versionFields(label, secretValue string) map[string]any {
	return map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", versionScript},
		"env": []map[string]any{{"name": "LABEL", "value": label}, {"name": "SECRET", "value": secretValue, "secret": true}},
	}
}

// TestDeploy_VersionsAndRollback は、デプロイと巻き戻しの流れを確かめる。
//   - 中身を変えると版が増え、反映が追いついてから running になり、新しい中身が届く
//   - 同じ中身(秘密の値を含む)を送り直しても、版が増えず、DB も Pod も変わらない
//   - 巻き戻すと前の版の中身で動き、版は増えない。その後のデプロイは、一番大きい版 + 1
func TestDeploy_VersionsAndRollback(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-deploy-versions", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("app", 1, versionFields("one", "secret-one")))
	waitDeployed(test, created.ID, 1, 1)
	waitLogs(test, tenantRow.ID, created.ID, "CONTENT LABEL=one SECRET=secret-one", 60*time.Second)

	assertSameContentKeepsEverything(test, tenantRow.ID, created.ID)

	// 中身を変える(秘密でない値): 版 2。応答の時点では、まだ反映されていないので progressing
	// 送る前に控える(送った後だと、API の呼び出しの遅れの間に新しい Pod ができて、入れ替わりを見逃す)
	before := podIdentities(test, tenantRow.ID, created.ID)
	changed := deploySpec(test, created.ID, versionFields("two", "secret-one"))
	if changed.SpecVersion != 2 || changed.Status != "progressing" {
		test.Fatalf("版 2 で progressing のはずが %+v でした", changed)
	}
	deployed := waitDeployed(test, created.ID, 2, 1)
	if deployed.ObservedSpecVersion == nil || *deployed.ObservedSpecVersion != 2 {
		test.Errorf("反映済みの版が 2 のはずが %+v でした", deployed)
	}
	waitLogs(test, tenantRow.ID, created.ID, "CONTENT LABEL=two SECRET=secret-one", 60*time.Second)
	if !podsAreNot(test, tenantRow.ID, created.ID, before) {
		test.Error("新しい版では Pod が入れ替わるはずです")
	}

	// 中身を変える(秘密の値だけ): 比べるのは、復号した値
	if secretChanged := deploySpec(test, created.ID, versionFields("two", "secret-two")); secretChanged.SpecVersion != 3 {
		test.Fatalf("秘密の値だけが違っても版 3 のはずが %+v でした", secretChanged)
	}
	waitDeployed(test, created.ID, 3, 1)
	waitLogs(test, tenantRow.ID, created.ID, "CONTENT LABEL=two SECRET=secret-two", 60*time.Second)

	assertRollbackThenDeploy(test, tenantRow.ID, created.ID)
}

// assertSameContentKeepsEverything は、同じ中身(env の並び順を変えたものを含む)を送り直しても、
// 版が増えず、running のままで、DB の generation と updated_at も、Pod も変わらないことを確かめる。
func assertSameContentKeepsEverything(test *testing.T, tenantID, workloadID string) {
	test.Helper()
	generation, updatedAt := workloadGeneration(test, workloadID)
	pods := podIdentities(test, tenantID, workloadID)
	reordered := versionFields("one", "secret-one")
	reordered["env"] = []map[string]any{{"name": "SECRET", "value": "secret-one", "secret": true}, {"name": "LABEL", "value": "one"}}
	cases := []struct {
		name   string
		fields map[string]any
	}{
		{"そのまま送り直しても", versionFields("one", "secret-one")},
		{"env の順番を変えて送り直しても", reordered},
	}
	for _, testCase := range cases {
		test.Run(testCase.name+"、版は 1 のまま running", func(test *testing.T) {
			got := deploySpec(test, workloadID, testCase.fields)
			if got.SpecVersion != 1 || got.Status != "running" {
				test.Errorf("版 1 のまま running のはずが %+v でした", got)
			}
		})
	}
	if count := specCount(test, workloadID); count != 1 {
		test.Errorf("Spec は版 1 の 1 件のはずが %d 件でした", count)
	}
	if gotGeneration, gotUpdatedAt := workloadGeneration(test, workloadID); gotGeneration != generation || !gotUpdatedAt.Equal(updatedAt) {
		test.Errorf("generation と updated_at は変わらないはずが %d、%s から %d、%s になりました", generation, updatedAt, gotGeneration, gotUpdatedAt)
	}
	consistently(test, 8*time.Second, "Pod が入れ替わらないこと", func() (bool, string) {
		now := podIdentities(test, tenantID, workloadID)
		return sameStrings(now, pods), strings.Join(now, ",")
	})
}

// assertRollbackThenDeploy は、巻き戻すと前の版の中身で動き、版は増えず、今の版への巻き戻しは何もしなく、
// その後のデプロイが一番大きい版 + 1 になることを確かめる。
func assertRollbackThenDeploy(test *testing.T, tenantID, workloadID string) {
	test.Helper()
	rolled := rollbackTo(test, workloadID, 1)
	if rolled.SpecVersion != 1 || rolled.Status != "progressing" {
		test.Fatalf("版 1 に戻り progressing のはずが %+v でした", rolled)
	}
	waitDeployed(test, workloadID, 1, 1)
	waitLogs(test, tenantID, workloadID, "CONTENT LABEL=one SECRET=secret-one", 60*time.Second)
	if versions := podSpecVersions(test, tenantID, workloadID); len(versions) != 1 || versions[0] != "1" {
		test.Errorf("動いている Pod は版 1 だけのはずが %v でした", versions)
	}
	if count := specCount(test, workloadID); count != 3 {
		test.Errorf("巻き戻しでは版が増えず、3 件のままのはずが %d 件でした", count)
	}

	// 今の版へ巻き戻しても何も起きない
	generation, _ := workloadGeneration(test, workloadID)
	if same := rollbackTo(test, workloadID, 1); same.SpecVersion != 1 || same.Status != "running" {
		test.Errorf("今の版への巻き戻しは running のままのはずが %+v でした", same)
	}
	if after, _ := workloadGeneration(test, workloadID); after != generation {
		test.Errorf("今の版への巻き戻しで generation が変わりました(%d から %d)", generation, after)
	}
	cases := []struct {
		name       string
		body       map[string]any
		wantStatus int
		wantCode   string
	}{
		{"無い版", map[string]any{"version": 99}, http.StatusNotFound, "not_found"},
		{"int32 を超える版", map[string]any{"version": 4294967296}, http.StatusNotFound, "not_found"},
		{"0 の版", map[string]any{"version": 0}, http.StatusBadRequest, "invalid_request"},
		{"版を省く", map[string]any{}, http.StatusBadRequest, "invalid_request"},
	}
	for _, testCase := range cases {
		test.Run("巻き戻しの断り: "+testCase.name, func(test *testing.T) {
			response := send(test, request{method: http.MethodPost, path: "/api/v1/workloads/" + workloadID + "/rollback", body: testCase.body})
			expectError(test, response, testCase.wantStatus, testCase.wantCode)
		})
	}

	// 巻き戻した後のデプロイは、番号を使い回さず、一番大きい版 3 の次の 4
	if next := deploySpec(test, workloadID, versionFields("four", "secret-one")); next.SpecVersion != 4 {
		test.Fatalf("巻き戻した後のデプロイは版 4 のはずが %+v でした", next)
	}
	waitDeployed(test, workloadID, 4, 1)
	waitLogs(test, tenantID, workloadID, "CONTENT LABEL=four SECRET=secret-one", 60*time.Second)
}

// TestDeploy_Rejections は、デプロイと巻き戻しの断り方を確かめる。
// 入力の誤りの場所に spec. が付かないこと、イメージが無いときの場所が image であること、削除中は 409 になること。
func TestDeploy_Rejections(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-deploy-rejections", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("idle", 0, nil))
	specsPath := "/api/v1/workloads/" + created.ID + "/specs"

	cases := []struct {
		name      string
		body      map[string]any
		wantCode  string
		wantField string
	}{
		{"ポートの番号が範囲外", specBodyOf(map[string]any{"ports": []map[string]any{{"name": "web", "port": 0, "protocol": "http"}}}), "invalid_request", "ports[0].port"},
		{"image が無い", map[string]any{}, "invalid_request", "image"},
		{"ヘルスチェックが、無いポートを指す", specBodyOf(map[string]any{"health_check": map[string]any{"readiness": map[string]any{"type": "tcp", "port": "none"}}}), "invalid_request", "health_check.readiness.port"},
		{"無いイメージ", map[string]any{"image": "docker.io/library/launchs-e2e-no-such-image:none"}, "image_not_found", "image"},
		{"知らない項目", specBodyOf(map[string]any{"spec": map[string]any{"image": "x"}}), "invalid_request", "spec"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			body := expectError(test, send(test, request{method: http.MethodPost, path: specsPath, body: testCase.body}), http.StatusBadRequest, testCase.wantCode)
			if len(body.Error.Details) == 0 || body.Error.Details[0].Field != testCase.wantField {
				test.Errorf("details の項目が %s のはずが %+v でした", testCase.wantField, body.Error.Details)
			}
		})
	}
	if count := specCount(test, created.ID); count != 1 {
		test.Errorf("断られたデプロイで版が増えています: %d 件", count)
	}

	missing := "/api/v1/workloads/0190a1b2-0000-7000-8000-00000000ffff"
	expectError(test, send(test, request{method: http.MethodPost, path: missing + "/specs", body: specBodyOf(nil)}), http.StatusNotFound, "not_found")
	expectError(test, send(test, request{method: http.MethodPost, path: missing + "/rollback", body: map[string]any{"version": 1}}), http.StatusNotFound, "not_found")

	deleteWorkload(test, created.ID)
	expectError(test, send(test, request{method: http.MethodPost, path: specsPath, body: specBodyOf(nil)}), http.StatusConflict, "deleting")
	expectError(test, send(test, request{method: http.MethodPost, path: "/api/v1/workloads/" + created.ID + "/rollback", body: map[string]any{"version": 1}}), http.StatusConflict, "deleting")
}
