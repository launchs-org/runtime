package registry

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/shared/secret"
)

// basicAuthHandler は、user と pass の Basic 認証が要るレジストリの応答を作る。
func basicAuthHandler(user, pass string) func(http.ResponseWriter, *http.Request) {
	manifest := manifestHandler("application/vnd.oci.image.manifest.v1+json", imageDigest)
	return func(writer http.ResponseWriter, request *http.Request) {
		if gotUser, gotPass, ok := request.BasicAuth(); !ok || gotUser != user || gotPass != pass {
			writer.Header().Set("WWW-Authenticate", `Basic realm="fake"`)
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		manifest(writer, request)
	}
}

// TestClient_ResolveWithAuth は、認証の要るレジストリを、認証情報で引けることと、無いか誤りなら「イメージが無い」になることを確かめる。
func TestClient_ResolveWithAuth(test *testing.T) {
	fake := newFakeRegistry(test, basicAuthHandler("user", "pass"))
	image := rule.ImageRef(fake.host() + "/team/app:1.0")
	client := newTestClient(5 * time.Second)

	got, err := client.Resolve(test.Context(), image, &rule.RegistryAuth{Username: "user", Password: secret.NewValue("pass")})
	if err != nil || got != rule.ImageDigest(fake.host()+"/team/app@"+imageDigest) {
		test.Fatalf("認証して引けるはずが %s、%v でした", got, err)
	}
	for name, auth := range map[string]*rule.RegistryAuth{
		"誤った password": {Username: "user", Password: secret.NewValue("wrong")},
		"認証情報が無い":      nil,
	} {
		if _, err := client.Resolve(test.Context(), image, auth); !errors.Is(err, rule.ErrImageNotFound) {
			test.Errorf("%s なら ErrImageNotFound のはずが %v でした", name, err)
		}
	}
}

// TestHTTPSOnlyAuth_PlainText は、認証の付いた平文の要求だけを止めることを確かめる。
func TestHTTPSOnlyAuth_PlainText(test *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) { writer.WriteHeader(http.StatusOK) }))
	test.Cleanup(server.Close)
	client := &http.Client{Transport: httpsOnlyAuth{inner: http.DefaultTransport}}
	send := func(authorization string) error {
		request, err := http.NewRequestWithContext(test.Context(), http.MethodGet, server.URL, nil)
		if err != nil {
			test.Fatal(err)
		}
		if authorization != "" {
			request.Header.Set("Authorization", authorization)
		}
		response, err := client.Do(request)
		if err != nil {
			return err
		}
		return response.Body.Close()
	}
	if err := send("Basic eDp5"); !errors.Is(err, errPlainAuth) {
		test.Errorf("平文の認証は止めるはずが %v でした", err)
	}
	if err := send(""); err != nil {
		test.Errorf("認証の無い要求は通るはずが %v でした", err)
	}
}
