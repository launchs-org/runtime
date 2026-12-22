package controller

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// TestWriteJSON_NoHTMLEscape は、応答の JSON が、<、>、& を < などに変えず、書かれた文字のまま返すことを確かめる。
// Spec の env と files の値は、利用者が書いた文字のまま返したいため。
func TestWriteJSON_NoHTMLEscape(test *testing.T) {
	recorder := httptest.NewRecorder()
	writeJSON(recorder, 200, map[string]string{"value": "<a href=\"x\">&</a>"})
	body := recorder.Body.String()
	// エスケープされた書き方(バックスラッシュと u003c など)は、書き間違いを避けるため、文字をつないで作る
	escaped := []string{"\\" + "u003c", "\\" + "u003e", "\\" + "u0026"}
	if !strings.Contains(body, "<a href=\\\"x\\\">&</a>") || strings.Contains(body, escaped[0]) || strings.Contains(body, escaped[1]) || strings.Contains(body, escaped[2]) {
		test.Errorf("HTML の文字を変えずに返すはずが %s でした", body)
	}
}
