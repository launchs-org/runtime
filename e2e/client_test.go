package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"
)

// httpClient は runner に送るときの HTTP クライアント。応答が無いまま待ち続けないよう上限を付ける。
//
// テストの補助で、全テストが同じものを使う(TestMain の外に持ち回れないため、グローバルに持つ)。
var httpClient = &http.Client{Timeout: 30 * time.Second} //nolint:gochecknoglobals // 上のとおり

// apiResponse は runner の応答。
type apiResponse struct {
	status int
	header http.Header
	body   []byte
}

// apiError は runner のエラーの形 {error: {code, message, details}}。
type apiError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Details []struct {
			Field   string `json:"field"`
			Message string `json:"message"`
		} `json:"details"`
	} `json:"error"`
}

// request は runner に送る内容。
type request struct {
	method        string
	path          string
	body          any    // nil なら本文なし。[]byte ならそのまま送る
	contentType   string // 空なら、本文があるときは application/json
	authorization *string
	headers       map[string]string // 足すヘッダー(traceparent など)
}

// paasAuthorization は PaaS の鍵の Authorization ヘッダーの値。
func paasAuthorization() *string {
	value := "Bearer " + env.paasAPIKey
	return &value
}

// send は runner に送り、応答を返す。送れなかったときはテストを止める。
// authorization が nil なら PaaS の鍵を付ける(鍵なしを確かめるときは空文字を指す)。
func send(test *testing.T, input request) apiResponse {
	test.Helper()
	var reader io.Reader
	contentType := input.contentType
	switch body := input.body.(type) {
	case nil:
	case []byte:
		reader = bytes.NewReader(body)
	default:
		encoded, err := json.Marshal(body)
		if err != nil {
			test.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
		if contentType == "" {
			contentType = "application/json"
		}
	}

	httpRequest, err := http.NewRequestWithContext(test.Context(), input.method, env.runnerURL+input.path, reader)
	if err != nil {
		test.Fatal(err)
	}
	if contentType != "" {
		httpRequest.Header.Set("Content-Type", contentType)
	}
	for name, value := range input.headers {
		httpRequest.Header.Set(name, value)
	}
	authorization := input.authorization
	if authorization == nil {
		authorization = paasAuthorization()
	}
	if *authorization != "" {
		httpRequest.Header.Set("Authorization", *authorization)
	}

	response, err := httpClient.Do(httpRequest)
	if err != nil {
		test.Fatalf("%s %s を送れません: %v", input.method, input.path, err)
	}
	defer func() {
		// 読み終えた後の片付けなので、閉じる失敗は見ない
		_ = response.Body.Close()
	}()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		test.Fatal(err)
	}
	return apiResponse{status: response.StatusCode, header: response.Header, body: body}
}

// expectStatus は HTTP の番号を確かめる。違えば本文も出してテストを止める。
func expectStatus(test *testing.T, response apiResponse, want int) {
	test.Helper()
	if response.status != want {
		test.Fatalf("HTTP の番号が %d のはずが %d でした: %s", want, response.status, response.body)
	}
}

// expectError は HTTP の番号と、エラーの code を確かめる。
func expectError(test *testing.T, response apiResponse, wantStatus int, wantCode string) apiError {
	test.Helper()
	expectStatus(test, response, wantStatus)
	if contentType := response.header.Get("Content-Type"); contentType != "application/json" {
		test.Fatalf("Content-Type が application/json のはずが %q でした", contentType)
	}
	var body apiError
	if err := json.Unmarshal(response.body, &body); err != nil {
		test.Fatalf("エラーの形で読めません: %v(%s)", err, response.body)
	}
	if body.Error.Code != wantCode {
		test.Fatalf("code が %q のはずが %q でした: %s", wantCode, body.Error.Code, response.body)
	}
	if body.Error.Message == "" {
		test.Fatalf("message が空です: %s", response.body)
	}
	return body
}
