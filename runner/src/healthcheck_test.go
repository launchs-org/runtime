package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestHealthcheck_Status(test *testing.T) {
	cases := []struct {
		name    string
		status  int
		wantErr bool
	}{
		{name: "200 が返れば成功する", status: http.StatusOK},
		{name: "503 が返れば失敗する", status: http.StatusServiceUnavailable, wantErr: true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.URL.Path != "/healthz" {
					test.Errorf("/healthz を呼ぶはずが %s でした", request.URL.Path)
				}
				writer.WriteHeader(testCase.status)
			}))
			test.Cleanup(server.Close)
			parsed, err := url.Parse(server.URL)
			if err != nil {
				test.Fatal(err)
			}
			err = healthcheck(net.JoinHostPort("0.0.0.0", parsed.Port()))
			if (err != nil) != testCase.wantErr {
				test.Fatalf("エラーの有無が違います: %v", err)
			}
		})
	}
}

func TestHealthcheck_Unreachable(test *testing.T) {
	// 何も待ち受けていないポート(閉じたサーバーのポート)を呼ぶと失敗する
	server := httptest.NewServer(http.NotFoundHandler())
	parsed, err := url.Parse(server.URL)
	if err != nil {
		test.Fatal(err)
	}
	server.Close()
	if err := healthcheck(net.JoinHostPort("0.0.0.0", parsed.Port())); err == nil {
		test.Fatal("つながらないのに成功しました")
	}
}

func TestIsHealthcheck_Args(test *testing.T) {
	if !isHealthcheck([]string{"healthcheck"}) || isHealthcheck(nil) || isHealthcheck([]string{"other"}) {
		test.Fatal("healthcheck の引数だけが true のはずです")
	}
}
