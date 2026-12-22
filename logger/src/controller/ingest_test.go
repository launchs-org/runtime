package controller

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/launchs-org/logger/model"
)

const testKey = "test-ingest-key-0000000000000000"

// fakeAuthenticator は、決めた鍵だけを通す、Authenticator の偽物。
type fakeAuthenticator struct{}

// Authenticate は、決めた鍵と同じかを返す。
func (fakeAuthenticator) Authenticate(token string) bool { return token == testKey }

// fakeIngester は、受け取った行を記録する、Ingester の偽物。
type fakeIngester struct {
	calls     int
	raws      []model.RawEntry
	malformed int
	err       error
}

// Ingest は、受け取った行を記録して、決めた結果を返す。
func (fake *fakeIngester) Ingest(_ context.Context, raws []model.RawEntry, malformed int) (model.IngestResult, error) {
	fake.calls++
	fake.raws, fake.malformed = raws, malformed
	if fake.err != nil {
		return model.IngestResult{}, fake.err
	}
	return model.IngestResult{Accepted: len(raws), Dropped: malformed}, nil
}

// fakePinger は、決めたエラーを返す、DatabasePinger の偽物。
type fakePinger struct{ err error }

// Ping は、決めたエラーを返す。
func (fake fakePinger) Ping(context.Context) error { return fake.err }

// send は、ルーターに1つのリクエストを送り、応答を返す。token が空なら Authorization を付けない。
func send(handler http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

// newTestRouter は、偽物をつないだルーターを作る。
func newTestRouter(ingester *fakeIngester, pinger fakePinger) http.Handler {
	return NewRouter(NewHealthController(pinger), NewIngestController(fakeAuthenticator{}, ingester))
}

// TestIngestController_Auth は、鍵が無いか違えば 401 で、本文を読まず、書きもしないことを確かめる。
func TestIngestController_Auth(test *testing.T) {
	cases := []struct {
		name  string
		token string
	}{
		{name: "鍵が無ければ 401", token: ""},
		{name: "違う鍵なら 401", token: "wrong-key-000000000000000000000000"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			ingester := &fakeIngester{}
			recorder := send(newTestRouter(ingester, fakePinger{}), http.MethodPost, "/ingest", testCase.token, `[{}]`)
			if recorder.Code != http.StatusUnauthorized {
				test.Fatalf("401 のはずが %d でした", recorder.Code)
			}
			if recorder.Header().Get("WWW-Authenticate") == "" || ingester.calls != 0 {
				test.Error("認証の方式を伝え、書かないはずです")
			}
		})
	}
}

// TestIngestController_Status は、本文の読み方ごとの応答の番号を確かめる(送り直して直るものは 5xx、直らないものは 4xx)。
func TestIngestController_Status(test *testing.T) {
	cases := []struct {
		name      string
		body      string
		err       error
		want      int
		wantCalls int
	}{
		{name: "配列を書けたら 200", body: `[{"message":"a"},{"message":"b"}]`, want: http.StatusOK, wantCalls: 1},
		{name: "空の配列も 200", body: `[]`, want: http.StatusOK, wantCalls: 1},
		{name: "配列でなければ 400", body: `{"message":"a"}`, want: http.StatusBadRequest},
		{name: "壊れた JSON は 400", body: `[{"message":`, want: http.StatusBadRequest},
		{name: "空の本文は 400", body: ``, want: http.StatusBadRequest},
		{name: "配列の後ろに続くものがあれば 400", body: `[] []`, want: http.StatusBadRequest},
		{name: "DB に書けなければ 503", body: `[{"message":"a"}]`, err: errors.New("DB が落ちています"), want: http.StatusServiceUnavailable, wantCalls: 1},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			ingester := &fakeIngester{err: testCase.err}
			recorder := send(newTestRouter(ingester, fakePinger{}), http.MethodPost, "/ingest", testKey, testCase.body)
			if recorder.Code != testCase.want || ingester.calls != testCase.wantCalls {
				test.Fatalf("番号は %d、書く回数は %d のはずが %d、%d でした", testCase.want, testCase.wantCalls, recorder.Code, ingester.calls)
			}
		})
	}
}

// TestIngestController_MalformedElement は、読めない1件が、同じ本文のほかの行を巻き込まず、数えて捨てられることを確かめる。
func TestIngestController_MalformedElement(test *testing.T) {
	ingester := &fakeIngester{}
	body := `[{"message":"a","spec_version":"1"}, 5, {"message":3}, "text", {"message":"b"}, null]`
	recorder := send(newTestRouter(ingester, fakePinger{}), http.MethodPost, "/ingest", testKey, body)
	if recorder.Code != http.StatusOK {
		test.Fatalf("200 のはずが %d でした", recorder.Code)
	}
	// 数の 5、型の違う message、文字列 "text" の 3 件が読めない。null は空の1件になり、service が捨てる
	if ingester.malformed != 3 || len(ingester.raws) != 3 || ingester.raws[0].Message != "a" || ingester.raws[1].Message != "b" {
		test.Errorf("読めない 3 件を数え、残りを渡すはずが %+v、%d でした", ingester.raws, ingester.malformed)
	}
	if !strings.Contains(recorder.Body.String(), `"accepted":3`) {
		test.Errorf("結果が応答に入っていません: %s", recorder.Body.String())
	}
}

// TestIngestController_TooLarge は、本文が 16MiB を超えたら 413 で、書かないことを確かめる。
func TestIngestController_TooLarge(test *testing.T) {
	ingester := &fakeIngester{}
	body := `[{"message":"` + strings.Repeat("x", maxIngestBytes) + `"}]`
	recorder := send(newTestRouter(ingester, fakePinger{}), http.MethodPost, "/ingest", testKey, body)
	if recorder.Code != http.StatusRequestEntityTooLarge || ingester.calls != 0 {
		test.Fatalf("413 で書かないはずが %d、%d 回でした", recorder.Code, ingester.calls)
	}
}

// TestIngestController_NoContentInLogs は、書けなかったときに、受け取った中身(利用者のログ)を、応答にも logger のログにも出さないことを確かめる。
func TestIngestController_NoContentInLogs(test *testing.T) {
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, nil)))
	test.Cleanup(func() { slog.SetDefault(previous) })

	ingester := &fakeIngester{err: errors.New("DB が落ちています")}
	recorder := send(newTestRouter(ingester, fakePinger{}), http.MethodPost, "/ingest", testKey, `[{"message":"利用者の秘密の文字列"}]`)
	if recorder.Code != http.StatusServiceUnavailable {
		test.Fatalf("503 のはずが %d でした", recorder.Code)
	}
	if strings.Contains(recorder.Body.String(), "利用者の秘密の文字列") || strings.Contains(logged.String(), "利用者の秘密の文字列") {
		test.Error("受け取った中身が、応答かログに出ています")
	}
	if !strings.Contains(logged.String(), "送り直してもらいます") {
		test.Error("失敗がログに残っていません")
	}
}

// TestHealthController_Handle は、DB に接続できれば 200、できなければ 503 で、認証は要らないことを確かめる。
func TestHealthController_Handle(test *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{name: "接続できれば 200", want: http.StatusOK},
		{name: "接続できなければ 503", err: errors.New("切れています"), want: http.StatusServiceUnavailable},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			recorder := send(newTestRouter(&fakeIngester{}, fakePinger{err: testCase.err}), http.MethodGet, "/healthz", "", "")
			if recorder.Code != testCase.want {
				test.Fatalf("%d のはずが %d でした", testCase.want, recorder.Code)
			}
			if strings.Contains(recorder.Body.String(), "切れています") {
				test.Error("原因を応答に出しています")
			}
		})
	}
}

// TestRouter_NotFound は、知らないパスが、決まった形の 404 になることを確かめる。
func TestRouter_NotFound(test *testing.T) {
	recorder := send(newTestRouter(&fakeIngester{}, fakePinger{}), http.MethodGet, "/other", testKey, "")
	if recorder.Code != http.StatusNotFound || !strings.Contains(recorder.Body.String(), `"code":"not_found"`) {
		test.Errorf("決まった形の 404 のはずが %d %s でした", recorder.Code, recorder.Body.String())
	}
}
