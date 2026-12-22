package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// 状態が変わるのを待つ上限。reconciler と watcher の間隔は 1 秒だが、namespace が消え終わるまでは時間がかかる。
const (
	readyTimeout = 60 * time.Second
	goneTimeout  = 120 * time.Second
)

// tenantQuota は、API の Tenant の上限。
type tenantQuota struct {
	CPUMillis           int `json:"cpu_millis"`
	MemoryMiB           int `json:"memory_mib"`
	EphemeralStorageMiB int `json:"ephemeral_storage_mib"`
	VolumeGiB           int `json:"volume_gib"`
	Workloads           int `json:"workloads"`
}

// tenant は、API の Tenant。
type tenant struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	Status    string      `json:"status"`
	Reason    *string     `json:"reason"`
	Quota     tenantQuota `json:"quota"`
	CreatedAt string      `json:"created_at"`
}

// decodeTenant は、応答の本文を Tenant として読む。
func decodeTenant(test *testing.T, response apiResponse) tenant {
	test.Helper()
	var result tenant
	if err := json.Unmarshal(response.body, &result); err != nil {
		test.Fatalf("Tenant の形で読めません: %v(%s)", err, response.body)
	}
	return result
}

// createTenant は Tenant を作り(202 で creating)、テストの最後に消す。
// テストごとに自分の Tenant を作るので、他のテストの Tenant に影響されない。
func createTenant(test *testing.T, body any) tenant {
	test.Helper()
	response := send(test, request{method: http.MethodPost, path: "/api/v1/tenants", body: body})
	expectStatus(test, response, http.StatusAccepted)
	created := decodeTenant(test, response)
	if created.Status != "creating" || created.ID == "" {
		test.Fatalf("202 で creating のはずが %s でした", response.body)
	}
	test.Cleanup(func() {
		// test.Context() は後片付けの前に取り消されるので、取り消しを引き継がない context で送る
		deleteTenantQuietly(context.WithoutCancel(test.Context()), created.ID)
	})
	return created
}

// deleteTenantQuietly は、後片付けとして Tenant の削除を受け付けさせる。失敗してもテストの結果にしない。
func deleteTenantQuietly(ctx context.Context, id string) {
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodDelete, env.runnerURL+"/api/v1/tenants/"+id, nil)
	if err != nil {
		return
	}
	httpRequest.Header.Set("Authorization", *paasAuthorization())
	response, err := httpClient.Do(httpRequest)
	if err != nil {
		return
	}
	_ = response.Body.Close() // 後片付けなので、閉じる失敗は見ない
}

// getTenant は Tenant を取得する。
func getTenant(test *testing.T, id string) apiResponse {
	test.Helper()
	return send(test, request{method: http.MethodGet, path: "/api/v1/tenants/" + id})
}

// waitTenantReady は、Tenant が ready になるのを待つ。
func waitTenantReady(test *testing.T, id string) tenant {
	test.Helper()
	var ready tenant
	eventually(test, readyTimeout, "Tenant が ready になること", func() (bool, string, error) {
		response := getTenant(test, id)
		if response.status != http.StatusOK {
			return false, string(response.body), nil
		}
		ready = decodeTenant(test, response)
		reason := ""
		if ready.Reason != nil {
			reason = *ready.Reason
		}
		return ready.Status == "ready", ready.Status + " " + reason, nil
	})
	return ready
}

// waitTenantGone は、Tenant が 404 になり、namespace も消えるのを待つ。
func waitTenantGone(test *testing.T, id string) {
	test.Helper()
	eventually(test, goneTimeout, "Tenant が消えること", func() (bool, string, error) {
		response := getTenant(test, id)
		if response.status == http.StatusNotFound {
			return true, "", nil
		}
		return false, "status " + string(response.body), nil
	})
	if _, err := env.kube.CoreV1().Namespaces().Get(test.Context(), "t-"+id, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		test.Errorf("行が消えた後は、namespace も無いはずが %v でした", err)
	}
}

// TestTenant_RejectsBadBodies は、JSON でない本文と、知らない項目と、必須の項目の抜けを断ることを確かめる。
func TestTenant_RejectsBadBodies(test *testing.T) {
	response := send(test, request{method: http.MethodPost, path: "/api/v1/tenants", body: []byte("name=a"), contentType: "text/plain"})
	expectError(test, response, http.StatusUnsupportedMediaType, "unsupported_media_type")

	response = send(test, request{method: http.MethodPost, path: "/api/v1/tenants", body: map[string]any{"name": "a", "unknown": 1}})
	expectError(test, response, http.StatusBadRequest, "invalid_request")

	response = send(test, request{method: http.MethodPost, path: "/api/v1/tenants", body: map[string]any{}})
	expectError(test, response, http.StatusBadRequest, "invalid_request")

	response = send(test, request{method: http.MethodPost, path: "/api/v1/tenants", body: map[string]any{"name": "a", "quota": map[string]any{"cpu_millis": -1}}})
	body := expectError(test, response, http.StatusBadRequest, "invalid_request")
	if len(body.Error.Details) != 1 || body.Error.Details[0].Field != "quota.cpu_millis" {
		test.Errorf("details に quota.cpu_millis が入るはずが %+v でした", body.Error.Details)
	}
}

// TestTenant_CreateBecomesReady は、作った Tenant が ready になり、namespace と上限と通信の制限ができることを確かめる。
func TestTenant_CreateBecomesReady(test *testing.T) {
	created := createTenant(test, map[string]any{"name": "e2e-create", "quota": map[string]any{"memory_mib": 2048, "workloads": 3}})
	if created.Quota.MemoryMiB != 2048 || created.Quota.Workloads != 3 || created.Quota.CPUMillis != 2000 || created.Quota.VolumeGiB != 50 {
		test.Errorf("指定した値と、省いた項目の既定値のはずが %+v でした", created.Quota)
	}
	waitTenantReady(test, created.ID)

	assertNamespace(test, created.ID)
	assertResourceQuota(test, created.ID)
	assertNetworkPolicy(test, created.ID)
}

// assertNamespace は、namespace に、Pod Security の baseline と、実行基盤の印と Tenant の ID のラベルが付くことを確かめる。
func assertNamespace(test *testing.T, id string) {
	test.Helper()
	namespace, err := env.kube.CoreV1().Namespaces().Get(test.Context(), "t-"+id, metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	wantLabels := map[string]string{
		"pod-security.kubernetes.io/enforce": "baseline",
		"launchs.org/tenant-id":              id,
		"app.kubernetes.io/managed-by":       "runner",
	}
	for key, want := range wantLabels {
		if namespace.Labels[key] != want {
			test.Errorf("namespace のラベル %s が %q のはずが %q でした", key, want, namespace.Labels[key])
		}
	}
}

// assertResourceQuota は、ResourceQuota が、指定した値(メモリ 2048)と、省いた項目の既定値になっていることを確かめる。
func assertResourceQuota(test *testing.T, id string) {
	test.Helper()
	quota, err := env.kube.CoreV1().ResourceQuotas("t-"+id).Get(test.Context(), "launchs-tenant", metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	hard := quota.Spec.Hard
	if hard.Name(corev1.ResourceRequestsCPU, "").MilliValue() != 2000 ||
		hard.Name(corev1.ResourceRequestsMemory, "").Value() != 2048<<20 ||
		hard.Name(corev1.ResourceRequestsEphemeralStorage, "").Value() != 10240<<20 ||
		hard.Name(corev1.ResourceRequestsStorage, "").Value() != 50<<30 {
		test.Errorf("ResourceQuota が、指定した値と既定値のはずが %v でした", hard)
	}
	if _, found := hard[corev1.ResourceLimitsCPU]; found {
		test.Error("limits.cpu は使わない決まりです")
	}
}

// assertNetworkPolicy は、NetworkPolicy があり、メタデータのアドレスを塞ぐことを確かめる。
func assertNetworkPolicy(test *testing.T, id string) {
	test.Helper()
	policy, err := env.kube.NetworkingV1().NetworkPolicies("t-"+id).Get(test.Context(), "launchs-tenant", metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	// compose.k3s.yaml が渡した範囲(Pod、Service、Docker のネットワーク)と、必ず塞ぐメタデータが、except に入る
	excepted := map[string]bool{}
	for _, rule := range policy.Spec.Egress {
		for _, peer := range rule.To {
			if peer.IPBlock != nil {
				for _, except := range peer.IPBlock.Except {
					excepted[except] = true
				}
			}
		}
	}
	for _, want := range []string{"10.42.0.0/16", "10.43.0.0/16", "172.28.0.0/16", "169.254.169.254/32"} {
		if !excepted[want] {
			test.Errorf("NetworkPolicy が %s を塞ぐはずが %v でした", want, excepted)
		}
	}
	// Ingress コントローラーの namespace(検証用は kube-system)からの通信を許す
	allowsIngress := false
	for _, rule := range policy.Spec.Ingress {
		for _, peer := range rule.From {
			allowsIngress = allowsIngress || (peer.NamespaceSelector != nil && peer.NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] == "kube-system")
		}
	}
	if !allowsIngress {
		test.Error("NetworkPolicy が Ingress コントローラーの namespace からの通信を許すはずです")
	}
}

// TestTenant_UpdateQuota は、上限を変えると ResourceQuota も変わることを確かめる。
func TestTenant_UpdateQuota(test *testing.T) {
	created := createTenant(test, map[string]any{"name": "e2e-update"})
	waitTenantReady(test, created.ID)

	response := send(test, request{method: http.MethodPatch, path: "/api/v1/tenants/" + created.ID, body: map[string]any{"quota": map[string]any{"memory_mib": 1024}}})
	expectStatus(test, response, http.StatusAccepted)
	updated := decodeTenant(test, response)
	if updated.Quota.MemoryMiB != 1024 || updated.Quota.CPUMillis != 2000 || updated.Name != "e2e-update" {
		test.Errorf("メモリだけが変わるはずが %+v でした", updated)
	}

	eventually(test, readyTimeout, "ResourceQuota のメモリが 1Gi になること", func() (bool, string, error) {
		quota, err := env.kube.CoreV1().ResourceQuotas("t-"+created.ID).Get(test.Context(), "launchs-tenant", metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return false, "ResourceQuota がまだありません", nil
		}
		if err != nil {
			return false, "", err
		}
		value := quota.Spec.Hard.Name(corev1.ResourceRequestsMemory, "").Value()
		return value == 1024<<20, quota.Spec.Hard.Memory().String(), nil
	})

	response = send(test, request{method: http.MethodPatch, path: "/api/v1/tenants/" + created.ID, body: map[string]any{}})
	expectError(test, response, http.StatusBadRequest, "invalid_request")
}

// TestTenant_ListAndGet は、一覧と取得が同じ内容で、limit と cursor で区切れることを確かめる。
func TestTenant_ListAndGet(test *testing.T) {
	var ids []string
	for _, name := range []string{"e2e-list-1", "e2e-list-2", "e2e-list-3"} {
		ids = append(ids, createTenant(test, map[string]any{"name": name}).ID)
	}

	// 2 件ずつ最後まで読む(他のテストの Tenant も混ざるので、自分の 3 件が、重複なく、作った順に出ることを見る)
	var seen []string
	cursor := ""
	for range 100 {
		path := "/api/v1/tenants?limit=2"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		response := send(test, request{method: http.MethodGet, path: path})
		expectStatus(test, response, http.StatusOK)
		var page struct {
			Items      []tenant `json:"items"`
			NextCursor *string  `json:"next_cursor"`
		}
		if err := json.Unmarshal(response.body, &page); err != nil {
			test.Fatal(err)
		}
		if len(page.Items) > 2 {
			test.Fatalf("limit=2 のはずが %d 件でした", len(page.Items))
		}
		for _, item := range page.Items {
			seen = append(seen, item.ID)
			if item.ID == ids[0] || item.ID == ids[1] || item.ID == ids[2] {
				got := getTenant(test, item.ID)
				expectStatus(test, got, http.StatusOK)
				if single := decodeTenant(test, got); single.Name != item.Name || single.Quota != item.Quota || single.CreatedAt != item.CreatedAt {
					test.Errorf("一覧と取得で内容が違います: %+v と %+v", item, single)
				}
			}
		}
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	assertOrderedOnce(test, seen, ids)

	response := send(test, request{method: http.MethodGet, path: "/api/v1/tenants?limit=0"})
	expectError(test, response, http.StatusBadRequest, "invalid_request")
	response = send(test, request{method: http.MethodGet, path: "/api/v1/tenants?cursor=broken"})
	expectError(test, response, http.StatusBadRequest, "invalid_request")
	response = send(test, request{method: http.MethodGet, path: "/api/v1/tenants/not-a-uuid"})
	expectError(test, response, http.StatusNotFound, "not_found")
}

// assertOrderedOnce は、seen の中に、want の ID が1回ずつ、この順で出ることを確かめる。
func assertOrderedOnce(test *testing.T, seen, want []string) {
	test.Helper()
	counts := map[string]int{}
	for _, id := range seen {
		counts[id]++
		if counts[id] > 1 {
			test.Fatalf("一覧に %s が重複しています", id)
		}
	}
	next := 0
	for _, id := range seen {
		if next < len(want) && id == want[next] {
			next++
		}
	}
	if next != len(want) {
		test.Errorf("作った順に %v が出るはずが %v でした", want, seen)
	}
}

// TestTenant_Delete は、削除すると deleting になり、namespace が消えた後で 404 になることと、削除中の変更が 409 になることを確かめる。
func TestTenant_Delete(test *testing.T) {
	created := createTenant(test, map[string]any{"name": "e2e-delete"})
	waitTenantReady(test, created.ID)

	response := send(test, request{method: http.MethodDelete, path: "/api/v1/tenants/" + created.ID})
	expectStatus(test, response, http.StatusAccepted)
	if deleting := decodeTenant(test, response); deleting.Status != "deleting" {
		test.Errorf("deleting のはずが %s でした", deleting.Status)
	}

	// 削除中の変更は 409。削除中にもう一度削除しても 202
	response = send(test, request{method: http.MethodPatch, path: "/api/v1/tenants/" + created.ID, body: map[string]any{"name": "renamed"}})
	expectError(test, response, http.StatusConflict, "deleting")
	response = send(test, request{method: http.MethodDelete, path: "/api/v1/tenants/" + created.ID})
	expectStatus(test, response, http.StatusAccepted)

	waitTenantGone(test, created.ID)
	response = send(test, request{method: http.MethodDelete, path: "/api/v1/tenants/" + created.ID})
	expectError(test, response, http.StatusNotFound, "not_found")
}

// TestTenant_RestoresNamespaceLabels は、Tenant の namespace から Pod Security のラベルを手で外されても、
// reconciler が戻すことを確かめる。外されたままだと、特権コンテナや hostPath を Kubernetes が拒否しなくなる。
func TestTenant_RestoresNamespaceLabels(test *testing.T) {
	test.Parallel()
	created := createReadyTenant(test, "e2e-tenant-labels", nil)
	namespaces := env.kube.CoreV1().Namespaces()
	namespace, err := namespaces.Get(test.Context(), "t-"+created.ID, metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	delete(namespace.Labels, "pod-security.kubernetes.io/enforce")
	if _, err := namespaces.Update(test.Context(), namespace, metav1.UpdateOptions{}); err != nil {
		test.Fatal(err)
	}
	eventually(test, 30*time.Second, "Pod Security のラベルが戻ること", func() (bool, string, error) {
		current, err := namespaces.Get(test.Context(), "t-"+created.ID, metav1.GetOptions{})
		if err != nil {
			return false, "", err
		}
		return current.Labels["pod-security.kubernetes.io/enforce"] == "baseline", "ラベルがまだ戻っていません", nil
	})
}
