package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// sample は読み込み先の例。
type sample struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func TestRequest_DecodeJSON(test *testing.T) {
	cases := []struct {
		name        string
		contentType string
		body        string
		wantStatus  int // 0 なら成功
		wantField   string
	}{
		{name: "正しい JSON なら読める", contentType: "application/json", body: `{"name":"api","count":2}`},
		{name: "charset 付きでも読める", contentType: "application/json; charset=utf-8", body: `{"name":"api"}`},
		{name: "Content-Type が無ければ 415", contentType: "", body: `{}`, wantStatus: http.StatusUnsupportedMediaType},
		{name: "text/plain なら 415", contentType: "text/plain", body: `{}`, wantStatus: http.StatusUnsupportedMediaType},
		{name: "壊れた JSON は 400", contentType: "application/json", body: `{"name":`, wantStatus: http.StatusBadRequest},
		{name: "空の本文は 400", contentType: "application/json", body: ``, wantStatus: http.StatusBadRequest},
		{name: "知らない項目は 400 で項目名が入る", contentType: "application/json", body: `{"nmae":"api"}`, wantStatus: http.StatusBadRequest, wantField: "nmae"},
		{name: "型が違えば 400 で項目名が入る", contentType: "application/json", body: `{"count":"two"}`, wantStatus: http.StatusBadRequest, wantField: "count"},
		{name: "値が2つあれば 400", contentType: "application/json", body: `{"name":"a"}{"name":"b"}`, wantStatus: http.StatusBadRequest},
		{name: "大きすぎる本文は 400", contentType: "application/json", body: `{"name":"` + strings.Repeat("a", maxRequestBytes) + `"}`, wantStatus: http.StatusBadRequest},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			request := httptest.NewRequestWithContext(test.Context(), http.MethodPost, "/", strings.NewReader(testCase.body))
			if testCase.contentType != "" {
				request.Header.Set("Content-Type", testCase.contentType)
			}
			recorder := httptest.NewRecorder()
			var target sample
			decodeErr := DecodeJSON(recorder, request, &target)

			if testCase.wantStatus == 0 {
				if decodeErr != nil {
					test.Fatalf("読めるはずが %v でした", decodeErr)
				}
				return
			}
			if decodeErr == nil {
				test.Fatal("断るはずが読めてしまいました")
			}
			if decodeErr.status != testCase.wantStatus {
				test.Errorf("HTTP の番号が %d のはずが %d でした", testCase.wantStatus, decodeErr.status)
			}
			if testCase.wantField != "" {
				if len(decodeErr.details) != 1 || decodeErr.details[0].Field != testCase.wantField {
					test.Errorf("details に項目 %q が入るはずが %+v でした", testCase.wantField, decodeErr.details)
				}
			}

			// 応答にしたときも、決まったエラーの形になる
			decodeErr.Write(recorder)
			if recorder.Code != testCase.wantStatus {
				test.Errorf("応答の番号が %d のはずが %d でした", testCase.wantStatus, recorder.Code)
			}
			decodeError(test, recorder)
		})
	}
}

// decodeError は応答の本文をエラーの形として読む。形が違えばテストを失敗にする。
func decodeError(test *testing.T, recorder *httptest.ResponseRecorder) ErrorContent {
	test.Helper()
	if contentType := recorder.Header().Get("Content-Type"); contentType != "application/json" {
		test.Fatalf("Content-Type が application/json のはずが %q でした", contentType)
	}
	var body ErrorBody
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		test.Fatalf("エラーの形で読めません: %v(%s)", err, recorder.Body.String())
	}
	if body.Error.Code == "" || body.Error.Message == "" {
		test.Fatalf("code と message が入っていません: %s", recorder.Body.String())
	}
	return body.Error
}
