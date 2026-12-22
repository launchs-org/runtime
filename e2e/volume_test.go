package e2e

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// volumeTimeout は、Volume の状態が変わるのを待つ上限。
const volumeTimeout = 2 * time.Minute

// volume は、API の Volume。
type volume struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	SizeGiB int     `json:"size_gib"`
	Status  string  `json:"status"`
	Reason  *string `json:"reason"`
}

// decodeVolume は、応答を Volume として読む。
func decodeVolume(test *testing.T, response apiResponse) volume {
	test.Helper()
	var result volume
	if err := json.Unmarshal(response.body, &result); err != nil {
		test.Fatalf("Volume の形で読めません: %v(%s)", err, response.body)
	}
	return result
}

// createVolume は Volume を作る。
func createVolume(test *testing.T, tenantID, name string, size int) volume {
	test.Helper()
	response := send(test, request{method: http.MethodPost, path: "/api/v1/tenants/" + tenantID + "/volumes",
		body: map[string]any{"name": name, "size_gib": size}})
	expectStatus(test, response, http.StatusAccepted)
	return decodeVolume(test, response)
}

// waitVolume は、Volume が status になるのを待つ。
func waitVolume(test *testing.T, id, status string) volume {
	test.Helper()
	var current volume
	eventually(test, volumeTimeout, "Volume が "+status+" になること", func() (bool, string, error) {
		response := send(test, request{method: http.MethodGet, path: "/api/v1/volumes/" + id})
		expectStatus(test, response, http.StatusOK)
		current = decodeVolume(test, response)
		return current.Status == status, current.Status, nil
	})
	return current
}

// TestVolume_Lifecycle は、作ると ready になり、減らせず、上限を超えられず、削除すると PVC と行が消えることを確かめる。
func TestVolume_Lifecycle(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-volume", map[string]any{"volume_gib": 5})
	created := createVolume(test, tenantRow.ID, "data", 2)
	if created.Status != "creating" {
		test.Fatalf("creating のはずが %s でした", created.Status)
	}
	waitVolume(test, created.ID, "ready")
	claim, err := env.kube.CoreV1().PersistentVolumeClaims("t-"+tenantRow.ID).Get(test.Context(), "data", metav1.GetOptions{})
	if err != nil || claim.Spec.Resources.Requests.Storage().String() != "2Gi" {
		test.Fatalf("2Gi の PVC のはずが %v でした", err)
	}

	path := "/api/v1/volumes/" + created.ID
	resize := func(size int) apiResponse {
		return send(test, request{method: http.MethodPatch, path: path, body: map[string]any{"size_gib": size}})
	}
	expectError(test, resize(1), http.StatusBadRequest, "invalid_request")
	expectError(test, resize(6), http.StatusConflict, "quota_exceeded")
	expectError(test, send(test, request{method: http.MethodPost, path: "/api/v1/tenants/" + tenantRow.ID + "/volumes",
		body: map[string]any{"name": "data", "size_gib": 1}}), http.StatusConflict, "name_taken")

	// まだマウントしていないのでディスクが無く、容量の変更はそのまま受け付けて ready(ディスクができてから増やす)
	expectStatus(test, resize(3), http.StatusAccepted)
	if current := waitVolume(test, created.ID, "ready"); current.SizeGiB != 3 || current.Reason != nil {
		test.Errorf("3GiB で理由なしのはずが %+v でした", current)
	}

	expectStatus(test, send(test, request{method: http.MethodDelete, path: path}), http.StatusAccepted)
	eventually(test, volumeTimeout, "Volume と PVC が消えること", func() (bool, string, error) {
		response := send(test, request{method: http.MethodGet, path: path})
		_, err := env.kube.CoreV1().PersistentVolumeClaims("t-"+tenantRow.ID).Get(test.Context(), "data", metav1.GetOptions{})
		if err != nil && !apierrors.IsNotFound(err) {
			return false, "", err
		}
		return response.status == http.StatusNotFound && apierrors.IsNotFound(err), strconv.Itoa(response.status), nil
	})
}

// firstItemID は、一覧の応答の最初の項目の id を返す。
func firstItemID(test *testing.T, response apiResponse) string {
	test.Helper()
	var page struct {
		Items []volume `json:"items"`
	}
	if err := json.Unmarshal(response.body, &page); err != nil || len(page.Items) == 0 {
		test.Fatalf("一覧が読めません: %v(%s)", err, response.body)
	}
	return page.Items[0].ID
}
