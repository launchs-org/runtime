package kube

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// writeKubeconfig は、決めた API サーバーとトークンにつなぐ kubeconfig を書き、そのパスを返す。
func writeKubeconfig(test *testing.T, server, token string) string {
	test.Helper()
	content := "apiVersion: v1\nkind: Config\ncurrent-context: test\n" +
		"clusters:\n- name: test\n  cluster:\n    server: " + server + "\n" +
		"users:\n- name: test\n  user:\n    token: " + token + "\n" +
		"contexts:\n- name: test\n  context:\n    cluster: test\n    user: test\n"
	path := filepath.Join(test.TempDir(), "kubeconfig")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		test.Fatal(err)
	}
	return path
}

// TestClient_Tracing は、Kubernetes への呼び出しが区間になり、認証の値が入らないことを確かめる。
func TestClient_Tracing(test *testing.T) {
	const token = "very-secret-token-0000000000"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"kind":"Namespace","apiVersion":"v1","metadata":{"name":"kube-system","uid":"uid-a"}}`)) // テストの応答。書く失敗は検証側で分かる
	}))
	test.Cleanup(server.Close)
	test.Setenv("KUBECONFIG", writeKubeconfig(test, server.URL, token))

	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	client, err := NewClient("", provider)
	if err != nil {
		test.Fatal(err)
	}

	ctx, parent := provider.Tracer("test").Start(test.Context(), "親")
	uid, err := client.ClusterUID(ctx)
	parent.End()
	if err != nil || uid != "uid-a" {
		test.Fatalf("uid-a のはずが %q(%v)でした", uid, err)
	}

	var child sdktrace.ReadOnlySpan
	for _, span := range recorder.Ended() {
		if span.Name() != "親" {
			child = span
		}
	}
	if child == nil {
		test.Fatal("Kubernetes への呼び出しの区間ができるはずでした")
	}
	if child.Parent().SpanID() != parent.SpanContext().SpanID() {
		test.Error("親の区間の中の区間になるはずでした")
	}
	for _, attribute := range child.Attributes() {
		if strings.Contains(attribute.Value.String(), token) || strings.Contains(strings.ToLower(string(attribute.Key)), "authorization") {
			test.Errorf("認証の値が区間の属性に入りました: %v", attribute)
		}
	}
}
