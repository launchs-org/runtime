package kube

import (
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

// TestNodeReader_ReadNode は、証明書を確かめられないノードには認証情報を送らず、転送、拒否、遅い応答をエラーにすることを確かめる。
func TestNodeReader_ReadNode(test *testing.T) {
	received := ""
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		received = request.Header.Get("Authorization")
		switch request.URL.Path {
		case "/redirect":
			http.Redirect(writer, request, "/stats", http.StatusFound)
		case "/forbidden":
			writer.WriteHeader(http.StatusForbidden)
		case "/slow":
			<-request.Context().Done()
		default:
			_, _ = writer.Write([]byte("body"))
		}
	}))
	defer server.Close()
	caFile := filepath.Join(test.TempDir(), "ca.crt")
	if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600); err != nil {
		test.Fatal(err)
	}
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		test.Fatal(err)
	}
	cases := []struct {
		name    string
		tls     NodeTLS
		path    string
		wantErr string // 空なら成功
		sent    bool   // 認証情報を送ってよいか
		lax     bool   // API サーバーの証明書を確かめない設定か
	}{
		{name: "API サーバーを確かめない設定でも、ノードは確かめる", path: "/stats", wantErr: "接続", lax: true},
		{name: "API サーバーを確かめない設定でも、指定した CA で読める", tls: NodeTLS{CAFile: caFile}, path: "/stats", sent: true, lax: true},
		{name: "確かめられない証明書なら、認証情報を送らない", path: "/stats", wantErr: "接続"},
		{name: "指定した CA で確かめられれば、読める", tls: NodeTLS{CAFile: caFile}, path: "/stats", sent: true},
		{name: "確かめない設定なら、読める", tls: NodeTLS{Insecure: true}, path: "/stats", sent: true},
		{name: "転送には従わない", tls: NodeTLS{CAFile: caFile}, path: "/redirect", wantErr: "302", sent: true},
		{name: "権限が無ければエラー", tls: NodeTLS{CAFile: caFile}, path: "/forbidden", wantErr: "403", sent: true},
		{name: "遅いノードは待ち切らない", tls: NodeTLS{CAFile: caFile}, path: "/slow", wantErr: "接続", sent: true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			received = ""
			client := NewClientFromClientset(fake.NewSimpleClientset(), "test")
			client.config = &rest.Config{Host: "https://api.example", BearerToken: "token-for-test", TLSClientConfig: rest.TLSClientConfig{Insecure: testCase.lax}}
			reader, err := client.NewNodeReader(testCase.tls, 500*time.Millisecond)
			if err != nil {
				test.Fatal(err)
			}
			reader.port = port
			body, err := reader.ReadNode(test.Context(), "127.0.0.1", testCase.path)
			if testCase.wantErr == "" && (err != nil || string(body) != "body") {
				test.Errorf("読めるはずが %q、%v でした", body, err)
			}
			if testCase.wantErr != "" && (err == nil || !strings.Contains(err.Error(), testCase.wantErr)) {
				test.Errorf("エラーは %q を含むはずが %v でした", testCase.wantErr, err)
			}
			if sent := received == "Bearer token-for-test"; sent != testCase.sent {
				test.Errorf("認証情報を送るか %v のはずが %v でした", testCase.sent, sent)
			}
		})
	}
}

// TestClient_NewNodeReader は、接続の設定が無ければ、作るときに失敗することを確かめる。
func TestClient_NewNodeReader(test *testing.T) {
	if _, err := NewClientFromClientset(fake.NewSimpleClientset(), "test").NewNodeReader(NodeTLS{}, time.Second); err == nil {
		test.Error("接続の設定が無ければ、失敗するはずです")
	}
}
