package controller

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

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
	return NewRouter(NewHealthController(pinger), NewIngestController[model.RawEntry](fakeAuthenticator{}, ingester, NewIngestGate(), NewRefusalWarner(time.Now)),
		NewIngestController[model.RawAccess](fakeAuthenticator{}, &fakeAccessIngester{}, NewIngestGate(), NewRefusalWarner(time.Now)))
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
		{name: "JSON の書き方の誤りは 400", body: `[{"message" 1}]`, want: http.StatusBadRequest},
		{name: "途中で終わった本文は、送り直せば直るので 503", body: `[{"message":`, want: http.StatusServiceUnavailable},
		{name: "空の本文も 503", body: ``, want: http.StatusServiceUnavailable},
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

// failingReader は、途中まで読ませてから、決めたエラーを返す io.Reader の偽物(受信が途中で切れた本文)。
type failingReader struct {
	head string
	err  error
	read bool
}

// Read は、最初に head を返し、その次からエラーを返す。
func (fake *failingReader) Read(buffer []byte) (int, error) {
	if fake.read {
		return 0, fake.err
	}
	fake.read = true
	return copy(buffer, fake.head), nil
}

// TestIngestController_BodyReadFailure は、本文の受信が切れた、時間切れになったときは 503 で、書かないことを確かめる
// (Fluent Bit は 4xx を送り直さずに捨てるので、直るものを 4xx にしてはいけない)。
func TestIngestController_BodyReadFailure(test *testing.T) {
	for _, readErr := range []error{io.ErrUnexpectedEOF, context.DeadlineExceeded, errors.New("connection reset by peer")} {
		ingester := &fakeIngester{}
		request := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/ingest", &failingReader{head: `[{"message":"a"},`, err: readErr})
		request.Header.Set("Authorization", "Bearer "+testKey)
		recorder := httptest.NewRecorder()
		newTestRouter(ingester, fakePinger{}).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusServiceUnavailable || ingester.calls != 0 {
			test.Errorf("%v: 503 で書かないはずが %d、%d 回でした", readErr, recorder.Code, ingester.calls)
		}
	}
}

// TestIngestController_Busy は、同時に処理する本文が上限に達していて、待っても空かなければ、本文を読まずに 503 を返し、終われば受け付けることを確かめる。
func TestIngestController_Busy(test *testing.T) {
	ingester := &fakeIngester{}
	ctrl := NewIngestController[model.RawEntry](fakeAuthenticator{}, ingester, NewIngestGate(), NewRefusalWarner(time.Now))
	ctrl.gate.wait = 10 * time.Millisecond
	for range maxConcurrentIngests {
		ctrl.gate.slots <- struct{}{}
	}
	handler := NewRouter(NewHealthController(fakePinger{}), ctrl, nil)
	recorder := send(handler, http.MethodPost, "/ingest", testKey, `[{"message":"a"}]`)
	if recorder.Code != http.StatusServiceUnavailable || ingester.calls != 0 || recorder.Header().Get("Retry-After") == "" {
		test.Fatalf("503 と Retry-After で、書かないはずが %d、%d 回でした", recorder.Code, ingester.calls)
	}
	<-ctrl.gate.slots
	if recorder := send(handler, http.MethodPost, "/ingest", testKey, `[{"message":"a"}]`); recorder.Code != http.StatusOK {
		test.Errorf("空きができたら 200 のはずが %d でした", recorder.Code)
	}
}

// TestIngestController_Waits は、枠が空くまで待った呼び出しを断らずに受け取り、待つ数が上限なら待たせずに断ることを確かめる。
// すぐに断ると、一斉の送り直しで、いつまでも入らない行が出るため。
func TestIngestController_Waits(test *testing.T) {
	synctest.Test(test, func(test *testing.T) {
		ingester := &fakeIngester{}
		ctrl := NewIngestController[model.RawEntry](fakeAuthenticator{}, ingester, NewIngestGate(), NewRefusalWarner(time.Now))
		for range maxConcurrentIngests {
			ctrl.gate.slots <- struct{}{}
		}
		handler := NewRouter(NewHealthController(fakePinger{}), ctrl, nil)
		codes := make(chan int, 1)
		go func() { codes <- send(handler, http.MethodPost, "/ingest", testKey, `[{"message":"a"}]`).Code }()
		time.Sleep(ingestWait - time.Second)
		synctest.Wait()
		if ingester.calls != 0 || len(ctrl.gate.waiting) != 1 {
			test.Fatalf("枠が空くまで待つはずが、%d 回書き、%d 個が待っていました", ingester.calls, len(ctrl.gate.waiting))
		}
		<-ctrl.gate.slots
		if code := <-codes; code != http.StatusOK || ingester.calls != 1 || len(ctrl.gate.waiting) != 0 || len(ctrl.gate.slots) != maxConcurrentIngests-1 {
			test.Errorf("空いたら 200 で、枠を返すはずが %d、%d 回、待ち %d、使用中 %d でした", code, ingester.calls, len(ctrl.gate.waiting), len(ctrl.gate.slots))
		}

		ctrl.gate.slots <- struct{}{}
		for range maxWaitingIngests {
			ctrl.gate.waiting <- struct{}{}
		}
		started := time.Now()
		if code := send(handler, http.MethodPost, "/ingest", testKey, `[]`).Code; code != http.StatusServiceUnavailable || time.Since(started) != 0 {
			test.Errorf("待つ数が上限なら、すぐに 503 のはずが %d、%v でした", code, time.Since(started))
		}
	})
}

// TestDecodeEntries_NoUpfrontAllocation は、要素の多い本文を読んでも、要素の数だけ先に確保しないことを確かめる
// (16MiB の [1,1,...] で、ヒープが 2.7GB になったことがあるため)。読み込みの途中の山は、ここでは測れない。
func TestDecodeEntries_NoUpfrontAllocation(test *testing.T) {
	body := "[" + strings.Repeat("1,", 2_000_000) + "1]"
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	raws, malformed, err := decodeEntries[model.RawEntry](strings.NewReader(body))
	runtime.GC()
	runtime.ReadMemStats(&after)
	if err != nil || malformed != 2_000_001 || len(raws) != 0 {
		test.Fatalf("全部が読めない要素として数えられるはずが %v、%d、%d でした", err, malformed, len(raws))
	}
	// 読み終えた後に、要素の数に比例した領域が残らないこと(読み込みの途中で溜め込む作りにしないため)
	if after.HeapAlloc > before.HeapAlloc && after.HeapAlloc-before.HeapAlloc > 50<<20 {
		test.Errorf("読み終えた後に %d MiB 残っています", (after.HeapAlloc-before.HeapAlloc)>>20)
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

// TestIngestController_TooManyEntries は、件数が上限ちょうどなら受け取り、1件でも超えたら 413 で書かないことを確かめる。
func TestIngestController_TooManyEntries(test *testing.T) {
	cases := []struct {
		name  string
		count int
		code  int
		calls int
	}{
		{name: "上限ちょうどは受け取る", count: maxIngestEntries, code: http.StatusOK, calls: 1},
		{name: "上限を1件超えたら断る", count: maxIngestEntries + 1, code: http.StatusRequestEntityTooLarge, calls: 0},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			ingester := &fakeIngester{}
			body := "[" + strings.Repeat("{},", testCase.count-1) + "{}]"
			recorder := send(newTestRouter(ingester, fakePinger{}), http.MethodPost, "/ingest", testKey, body)
			if recorder.Code != testCase.code || ingester.calls != testCase.calls {
				test.Fatalf("%d で %d 回のはずが %d、%d 回でした", testCase.code, testCase.calls, recorder.Code, ingester.calls)
			}
		})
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
