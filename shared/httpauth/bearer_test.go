package httpauth

import "testing"

func TestHTTPAuth_BearerToken(test *testing.T) {
	cases := []struct {
		name   string
		header string
		token  string
		found  bool
	}{
		{name: "Bearer と鍵なら取り出せる", header: "Bearer abc", token: "abc", found: true},
		{name: "方式の名前は大文字と小文字を区別しない", header: "bearer abc", token: "abc", found: true},
		{name: "鍵が空なら無い", header: "Bearer ", found: false},
		{name: "ヘッダーが空なら無い", header: "", found: false},
		{name: "別の方式なら無い", header: "Basic abc", found: false},
		{name: "方式だけなら無い", header: "Bearer", found: false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			token, found := BearerToken(testCase.header)
			if token != testCase.token || found != testCase.found {
				test.Errorf("token=%q found=%v、期待は %q %v", token, found, testCase.token, testCase.found)
			}
		})
	}
}
