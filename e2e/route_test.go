package e2e

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// routeTimeout は、Route の状態と、外からの通信の行き先が変わるのを待つ上限。
const routeTimeout = 2 * time.Minute

// route は、API の Route。
type route struct {
	ID         string `json:"id"`
	WorkloadID string `json:"workload_id"`
	Status     string `json:"status"`
}

// webFields は、どの path にも「name と path」を返す、http のポートを持つ Spec の項目。
func webFields(name string) map[string]any {
	return map[string]any{
		"ports": []map[string]any{{"name": "web", "port": 80, "protocol": "http"}, {"name": "raw", "port": 81, "protocol": "tcp"}},
		"files": []map[string]any{{"path": "/etc/nginx/conf.d/default.conf",
			"content": `server { listen 80; listen 81; location / { return 200 "` + name + ` $request_uri"; } }`}},
	}
}

// sendRoute は、Route の作成を送る。address は host と path をつないだもの(例: a.example.com/api)。
func sendRoute(test *testing.T, tenantID, address, workloadID, port string) apiResponse {
	test.Helper()
	host, path, _ := strings.Cut(address, "/")
	return send(test, request{method: http.MethodPost, path: "/api/v1/tenants/" + tenantID + "/routes",
		body: map[string]any{"host": host, "path": "/" + path, "workload_id": workloadID, "port": port}})
}

// decodeRoute は、応答を Route として読む。
func decodeRoute(test *testing.T, response apiResponse) route {
	test.Helper()
	var result route
	if err := json.Unmarshal(response.body, &result); err != nil {
		test.Fatalf("Route の形で読めません: %v(%s)", err, response.body)
	}
	return result
}

// createRoute は、web のポートに向けた Route を作り、ready になるのを待つ。
func createRoute(test *testing.T, tenantID, address, workloadID string) route {
	test.Helper()
	response := sendRoute(test, tenantID, address, workloadID, "web")
	expectStatus(test, response, http.StatusAccepted)
	return waitRoute(test, decodeRoute(test, response).ID)
}

// waitRoute は、Route が ready になるのを待つ。
func waitRoute(test *testing.T, id string) route {
	test.Helper()
	var current route
	eventually(test, routeTimeout, "Route が ready になること", func() (bool, string, error) {
		response := send(test, request{method: http.MethodGet, path: "/api/v1/routes/" + id})
		expectStatus(test, response, http.StatusOK)
		current = decodeRoute(test, response)
		return current.Status == "ready", current.Status, nil
	})
	return current
}

// visit は、クラスタの外から、Ingress コントローラーに host と path で要求し、番号と本文を返す。
// 届かなければ、番号は 0 で、本文の代わりに理由を返す(読み込みの途中などで、待てば直るため)。
func visit(ctx context.Context, host, path string) (int, string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	outgoing, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+env.ingress+path, nil)
	if err != nil {
		return 0, err.Error()
	}
	outgoing.Host = host
	response, err := http.DefaultClient.Do(outgoing)
	if err != nil {
		return 0, err.Error()
	}
	defer func() { _ = response.Body.Close() }() // 読み終わった後に閉じるだけなので、失敗は見ない
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return 0, err.Error()
	}
	return response.StatusCode, string(body)
}

// waitVisit は、host と path への要求が、status と body になるのを待つ(Ingress コントローラーが読み込むまで、少しかかるため)。
// body が空なら、番号だけを見る。
func waitVisit(test *testing.T, host, path string, status int, body string) {
	test.Helper()
	eventually(test, routeTimeout, host+path+" が "+http.StatusText(status)+" "+body+" になること", func() (bool, string, error) {
		gotStatus, gotBody := visit(test.Context(), host, path)
		return gotStatus == status && (body == "" || gotBody == body), http.StatusText(gotStatus) + " " + gotBody, nil
	})
}

// TestRoute_Traffic は、host と path で振り分け、付け替え、停止で 503、削除で届かなくなることを、外からの通信で確かめる。
func TestRoute_Traffic(test *testing.T) {
	test.Parallel()
	const host = "traffic.example.com"
	tenantRow := createReadyTenant(test, "e2e-route", nil)
	front := createWorkload(test, tenantRow.ID, workloadBody("front", 1, webFields("front")))
	api := createWorkload(test, tenantRow.ID, workloadBody("api", 1, webFields("api")))
	waitRunning(test, front.ID, 1)
	waitRunning(test, api.ID, 1)
	createRoute(test, tenantRow.ID, host+"/", front.ID)
	apiRoute := createRoute(test, tenantRow.ID, host+"/api", api.ID)

	// 長い path が勝ち、/ で区切った部分ごとに比べる
	waitVisit(test, host, "/", http.StatusOK, "front /")
	waitVisit(test, host, "/api", http.StatusOK, "api /api")
	waitVisit(test, host, "/api/users?page=1", http.StatusOK, "api /api/users?page=1")
	waitVisit(test, host, "/apix", http.StatusOK, "front /apix")
	waitVisit(test, "unknown.example.com", "/", http.StatusNotFound, "")

	// 付け替え
	path := "/api/v1/routes/" + apiRoute.ID
	response := send(test, request{method: http.MethodPatch, path: path, body: map[string]any{"workload_id": front.ID, "port": "web"}})
	expectStatus(test, response, http.StatusAccepted)
	if moved := decodeRoute(test, response); moved.Status != "creating" || moved.WorkloadID != front.ID {
		test.Errorf("付け替えた直後は creating のはずが %+v でした", moved)
	}
	waitRoute(test, apiRoute.ID)
	waitVisit(test, host, "/api", http.StatusOK, "front /api")

	// 向け先でなくなったので消せる。止めると 503、戻すと届く
	deleteWorkload(test, api.ID)
	scaleWorkload(test, front.ID, 0)
	waitVisit(test, host, "/", http.StatusServiceUnavailable, "")
	scaleWorkload(test, front.ID, 1)
	waitVisit(test, host, "/", http.StatusOK, "front /")

	// Route を消すと、短い path の Route に当たるようになり、行も消える
	expectStatus(test, send(test, request{method: http.MethodDelete, path: path}), http.StatusAccepted)
	eventually(test, routeTimeout, "Route の行が消えること", func() (bool, string, error) {
		status := send(test, request{method: http.MethodGet, path: path}).status
		return status == http.StatusNotFound, http.StatusText(status), nil
	})
	waitVisit(test, host, "/api", http.StatusOK, "front /api")
}

// TestRoute_Conflicts は、断るべき作成、向け先の削除、ポートを無くすデプロイと巻き戻しと、Tenant の削除で全部消えることを確かめる。
func TestRoute_Conflicts(test *testing.T) {
	test.Parallel()
	const host = "conflicts.example.com"
	tenantRow, other := createReadyTenant(test, "e2e-route-conflict", nil), createReadyTenant(test, "e2e-route-other", nil)
	// v1 は web が無く、v2 で足す(v1 への巻き戻しを断ることを確かめるため)
	web := createWorkload(test, tenantRow.ID, workloadBody("web", 0, nil))
	expectError(test, sendRoute(test, tenantRow.ID, host+"/", web.ID, "web"), http.StatusBadRequest, "invalid_request")
	deploySpec(test, web.ID, webFields("web"))
	created := createRoute(test, tenantRow.ID, host+"/", web.ID)

	foreign := createWorkload(test, other.ID, workloadBody("web", 0, webFields("web")))
	job := createWorkload(test, tenantRow.ID, map[string]any{"name": "once", "type": "job", "spec": specBodyOf(map[string]any{"command": []string{"true"}})})
	expectError(test, sendRoute(test, other.ID, host+"/other", foreign.ID, "web"), http.StatusConflict, "host_taken")
	expectError(test, sendRoute(test, tenantRow.ID, host+"/", web.ID, "web"), http.StatusConflict, "route_conflict")
	expectError(test, sendRoute(test, tenantRow.ID, host+"/raw", web.ID, "raw"), http.StatusBadRequest, "invalid_request")
	if response := sendRoute(test, tenantRow.ID, host+"/job", job.ID, "web"); response.status != http.StatusConflict {
		test.Errorf("job に向けると 409 のはずが %d(%s)でした", response.status, response.body)
	}

	workloadPath := "/api/v1/workloads/" + web.ID
	for name, input := range map[string]request{
		"削除":            {method: http.MethodDelete, path: workloadPath},
		"ポートを無くすデプロイ":   {method: http.MethodPost, path: workloadPath + "/specs", body: specBodyOf(nil)},
		"ポートの無い版への巻き戻し": {method: http.MethodPost, path: workloadPath + "/rollback", body: map[string]any{"version": 1}},
	} {
		if response := send(test, input); response.status != http.StatusConflict {
			test.Errorf("%s: Route が向いているので 409 のはずが %d(%s)でした", name, response.status, response.body)
		}
	}

	expectStatus(test, send(test, request{method: http.MethodDelete, path: "/api/v1/tenants/" + tenantRow.ID}), http.StatusAccepted)
	eventually(test, routeTimeout, "Tenant と Route が消えること", func() (bool, string, error) {
		tenantStatus := send(test, request{method: http.MethodGet, path: "/api/v1/tenants/" + tenantRow.ID}).status
		routeStatus := send(test, request{method: http.MethodGet, path: "/api/v1/routes/" + created.ID}).status
		return tenantStatus == http.StatusNotFound && routeStatus == http.StatusNotFound, http.StatusText(tenantStatus) + "、" + http.StatusText(routeStatus), nil
	})
	// host が空いたので、別の Tenant が使える
	createRoute(test, other.ID, host+"/", foreign.ID)
}

// webSocketScript は、WebSocket の握手に決まった鍵で答え、その後は受け取ったものをそのまま返す(nginx のイメージの nc で動かす)。
const webSocketScript = `while IFS= read -r line; do line=$(printf '%s' "$line" | tr -d '\r'); [ -z "$line" ] && break; done
printf 'HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: s3pPLMBiTxaQ9kYGzzhZRbK+xOo=\r\n\r\n'
exec cat
`

// TestRoute_WebSocket は、Route を通して WebSocket の握手ができ、その後に両方向に流れることを確かめる。
func TestRoute_WebSocket(test *testing.T) {
	test.Parallel()
	const host = "socket.example.com"
	tenantRow := createReadyTenant(test, "e2e-route-socket", nil)
	server := createWorkload(test, tenantRow.ID, workloadBody("socket", 1, map[string]any{
		"command": []string{"nc", "-lk", "-p", "8080", "-e", "sh", "/srv/socket.sh"},
		"ports":   []map[string]any{{"name": "web", "port": 8080, "protocol": "http"}},
		"files":   []map[string]any{{"path": "/srv/socket.sh", "content": webSocketScript}},
	}))
	waitRunning(test, server.ID, 1)
	createRoute(test, tenantRow.ID, host+"/", server.ID)
	eventually(test, routeTimeout, "WebSocket で送ったものが返ること", func() (bool, string, error) {
		detail := echoWebSocket(test.Context(), host)
		return detail == "", detail, nil
	})
}

// echoWebSocket は、握手をしてから、マスクした文字のフレームを2回送り、同じものが返るかを見る。だめなら、その様子を返す(うまくいけば空)。
func echoWebSocket(ctx context.Context, host string) string {
	connection, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", env.ingress)
	if err != nil {
		return err.Error()
	}
	defer func() { _ = connection.Close() }() // 使い終わった接続を閉じるだけなので、失敗は見ない
	if err := connection.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err.Error()
	}
	// 鍵は RFC 6455 の例の値(答えの Sec-WebSocket-Accept が決まっているもの)
	nonce := base64.StdEncoding.EncodeToString([]byte("the sample nonce"))
	handshake := "GET / HTTP/1.1\r\nHost: " + host + "\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n" +
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: " + nonce + "\r\n\r\n"
	if _, err := io.WriteString(connection, handshake); err != nil {
		return err.Error()
	}
	reader := bufio.NewReader(connection)
	response, err := http.ReadResponse(reader, nil)
	if err != nil {
		return err.Error()
	}
	_ = response.Body.Close() // 101 には本文が無い
	if response.StatusCode != http.StatusSwitchingProtocols || !strings.EqualFold(response.Header.Get("Upgrade"), "websocket") {
		return response.Status
	}
	for _, frame := range []string{"\x81\x85abcdhello", "\x81\x85efghworld"} {
		if _, err := io.WriteString(connection, frame); err != nil {
			return err.Error()
		}
		received := make([]byte, len(frame))
		if _, err := io.ReadFull(reader, received); err != nil {
			return err.Error()
		}
		if string(received) != frame {
			return "違うものが返りました"
		}
	}
	return ""
}
