package e2e

import (
	"net/http"
	"strconv"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// writeOnce は、/data に印が無ければ書き、中身を出し続けるスクリプト。
const writeOnce = `[ -f /data/marker ] || echo "$MARK" > /data/marker; echo "KEPT-$(cat /data/marker)-$MARK"; sleep 3600`

// mountedSpec は、volumeName を /data に置き、writeOnce を動かす Spec の項目。
func mountedSpec(volumeName, mark string) map[string]any {
	return map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", writeOnce},
		"env":    []map[string]any{{"name": "MARK", "value": mark}},
		"mounts": []map[string]any{{"volume": volumeName, "path": "/data"}},
	}
}

// deployImage は、e2eImage の新しい版を送る。
func deployImage(test *testing.T, workloadID string, fields map[string]any) {
	test.Helper()
	body := map[string]any{"image": e2eImage}
	for key, value := range fields {
		body[key] = value
	}
	expectStatus(test, send(test, request{method: http.MethodPost, path: "/api/v1/workloads/" + workloadID + "/specs", body: body}), http.StatusAccepted)
}

// TestVolume_MountKeepsData は、書いたデータが再起動と差し替えの後も残ること、専有の決まり、増やせない理由を確かめる。
func TestVolume_MountKeepsData(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-mount", nil)
	data := createVolume(test, tenantRow.ID, "data", 1)
	first := randomHex(test, 6)
	created := createWorkload(test, tenantRow.ID, workloadBody("db", 1, mountedSpec("data", first)))
	waitRunning(test, created.ID, 1)
	waitLogs(test, tenantRow.ID, created.ID, "KEPT-"+first+"-"+first, workloadReadyTimeout)

	// 専有の Volume を使うので、更新は Recreate
	deployment, err := env.kube.AppsV1().Deployments("t-"+tenantRow.ID).Get(test.Context(), "db", metav1.GetOptions{})
	if err != nil || deployment.Spec.Strategy.Type != appsv1.RecreateDeploymentStrategyType {
		test.Fatalf("Recreate のはずが %v でした", err)
	}

	workloadsPath := "/api/v1/tenants/" + tenantRow.ID + "/workloads"
	expectError(test, send(test, request{method: http.MethodPost, path: workloadsPath, body: workloadBody("other", 1, mountedSpec("data", first))}),
		http.StatusConflict, "volume_in_use")
	expectError(test, send(test, request{method: http.MethodPatch, path: "/api/v1/workloads/" + created.ID, body: map[string]any{"count": 2}}),
		http.StatusConflict, "dedicated_volume_count")
	expectError(test, send(test, request{method: http.MethodPost, path: workloadsPath, body: workloadBody("ghost", 1, mountedSpec("nothing", first))}),
		http.StatusConflict, "volume_not_found")
	volumePath := "/api/v1/volumes/" + data.ID
	expectError(test, send(test, request{method: http.MethodDelete, path: volumePath}), http.StatusConflict, "volume_in_use")

	// 中身を差し替えても、再起動しても、最初に書いた印が残る
	second := randomHex(test, 6)
	deployImage(test, created.ID, mountedSpec("data", second))
	waitLogs(test, tenantRow.ID, created.ID, "KEPT-"+first+"-"+second, workloadReadyTimeout)
	expectStatus(test, send(test, request{method: http.MethodPost, path: "/api/v1/workloads/" + created.ID + "/restart"}), http.StatusAccepted)
	waitRunning(test, created.ID, 1)
	waitLogs(test, tenantRow.ID, created.ID, "KEPT-"+first+"-"+second, workloadReadyTimeout)

	// ディスクができた後は、検証用の local-path は容量を増やせないので、resizing のまま理由が出る
	expectStatus(test, send(test, request{method: http.MethodPatch, path: volumePath, body: map[string]any{"size_gib": 2}}), http.StatusAccepted)
	eventually(test, volumeTimeout, "増やせない理由が出ること", func() (bool, string, error) {
		current := decodeVolume(test, send(test, request{method: http.MethodGet, path: volumePath}))
		return current.Status == "resizing" && current.Reason != nil, current.Status, nil
	})
}

// TestVolume_JobThenDelete は、job がマウントして書いた Volume を、終わった後は削除でき、
// 消した Volume を使う版には、作り直すまで戻せないことを確かめる。
func TestVolume_JobThenDelete(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-mount-job", nil)
	createVolume(test, tenantRow.ID, "data", 1)
	job := createJob(test, tenantRow.ID, "seed", `echo seeded > /data/marker`, map[string]any{
		"mounts": []map[string]any{{"volume": "data", "path": "/data"}},
	})
	waitJob(test, job.ID, "succeeded")

	mark := randomHex(test, 6)
	web := createWorkload(test, tenantRow.ID, workloadBody("web", 1, mountedSpec("data", mark)))
	waitLogs(test, tenantRow.ID, web.ID, "KEPT-seeded-"+mark, workloadReadyTimeout)

	// mounts の無い版にしてから、Volume を消す
	deployImage(test, web.ID, nil)
	waitWorkload(test, web.ID, "v2 になること", workloadReadyTimeout, func(current workload) bool {
		return current.Status == "running" && current.ObservedSpecVersion != nil && *current.ObservedSpecVersion == 2
	})
	listed := send(test, request{method: http.MethodGet, path: "/api/v1/tenants/" + tenantRow.ID + "/volumes"})
	expectStatus(test, listed, http.StatusOK)
	volumeID := firstItemID(test, listed)
	volumePath := "/api/v1/volumes/" + volumeID
	expectStatus(test, send(test, request{method: http.MethodDelete, path: volumePath}), http.StatusAccepted)
	eventually(test, volumeTimeout, "Volume が消えること", func() (bool, string, error) {
		response := send(test, request{method: http.MethodGet, path: volumePath})
		return response.status == http.StatusNotFound, strconv.Itoa(response.status), nil
	})
	rollback := request{method: http.MethodPost, path: "/api/v1/workloads/" + web.ID + "/rollback", body: map[string]any{"version": 1}}
	expectError(test, send(test, rollback), http.StatusConflict, "volume_not_found")
	createVolume(test, tenantRow.ID, "data", 1)
	expectStatus(test, send(test, rollback), http.StatusAccepted)
}
