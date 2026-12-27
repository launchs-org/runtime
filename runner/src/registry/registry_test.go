package registry

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// newTestClient は、127.0.0.0/8 への接続を許した Client を作る(テストの偽物のレジストリは 127.0.0.1 で待ち受けるため)。
func newTestClient(timeout time.Duration, options ...remote.Option) *Client {
	return NewClient(timeout, NewGuard([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}), options...)
}

// 偽物のレジストリが返す digest。
const (
	indexDigest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	imageDigest = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
)

// fakeRegistry は、レジストリの偽物。tag ごとの応答を決められ、問い合わせの数を数える。
type fakeRegistry struct {
	server  *httptest.Server
	queries atomic.Int32
	handler func(writer http.ResponseWriter, request *http.Request)
}

// newFakeRegistry は、偽物のレジストリを立てる。host は 127.0.0.1:ポート(go-containerregistry は http で通信する)。
func newFakeRegistry(test *testing.T, handler func(writer http.ResponseWriter, request *http.Request)) *fakeRegistry {
	test.Helper()
	fake := &fakeRegistry{handler: handler}
	fake.server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		fake.queries.Add(1)
		fake.handler(writer, request)
	}))
	test.Cleanup(fake.server.Close)
	return fake
}

// host は、イメージの名前の先頭に付けるレジストリの名前を返す。
func (fake *fakeRegistry) host() string {
	return strings.TrimPrefix(fake.server.URL, "http://")
}

// manifestHandler は、決めた digest を Docker-Content-Digest で返す、manifest の応答を作る。
func manifestHandler(mediaType, digest string) func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/v2/" {
			writer.WriteHeader(http.StatusOK)
			return
		}
		writer.Header().Set("Content-Type", mediaType)
		writer.Header().Set("Docker-Content-Digest", digest)
		writer.Header().Set("Content-Length", "100")
		writer.WriteHeader(http.StatusOK)
	}
}

// TestClient_Resolve は、タグから digest を取り出し、index の digest になることを確かめる。
func TestClient_Resolve(test *testing.T) {
	cases := []struct {
		name      string
		mediaType string
		digest    string
	}{
		{"単体のイメージは、その digest", "application/vnd.oci.image.manifest.v1+json", imageDigest},
		{"マルチアーキテクチャは、index の digest", "application/vnd.oci.image.index.v1+json", indexDigest},
		{"Docker 形式の manifest list も index の digest", "application/vnd.docker.distribution.manifest.list.v2+json", indexDigest},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := newFakeRegistry(test, manifestHandler(testCase.mediaType, testCase.digest))
			got, err := newTestClient(5*time.Second).Resolve(test.Context(), rule.ImageRef(fake.host()+"/team/app:1.0"), nil)
			if err != nil {
				test.Fatal(err)
			}
			if want := fake.host() + "/team/app@" + testCase.digest; got.String() != want {
				test.Errorf("%s のはずが %s でした", want, got)
			}
		})
	}
}

// TestClient_ResolveDigest は、digest で指定されたときは、問い合わせずにそのまま使うことを確かめる(タグとの併記でも digest を使う)。
func TestClient_ResolveDigest(test *testing.T) {
	fake := newFakeRegistry(test, manifestHandler("application/vnd.oci.image.index.v1+json", indexDigest))
	client := newTestClient(5 * time.Second)
	for _, image := range []string{fake.host() + "/team/app@" + imageDigest, fake.host() + "/team/app:1.0@" + imageDigest} {
		got, err := client.Resolve(test.Context(), rule.ImageRef(image), nil)
		if err != nil || got.String() != fake.host()+"/team/app@"+imageDigest {
			test.Errorf("digest のままのはずが %q、%v でした", got, err)
		}
	}
	if fake.queries.Load() != 0 {
		test.Errorf("問い合わせないはずが %d 回通信しました", fake.queries.Load())
	}
}

// TestClient_ResolveErrors は、レジストリの失敗を、API で区別するエラーにすることを確かめる。
func TestClient_ResolveErrors(test *testing.T) {
	cases := []struct {
		name   string
		status int
		want   error
	}{
		{"404 はイメージが無い", http.StatusNotFound, rule.ErrImageNotFound},
		{"401 もイメージが無い(Docker Hub は無いイメージに 401 を返す)", http.StatusUnauthorized, rule.ErrImageNotFound},
		{"403 もイメージが無い", http.StatusForbidden, rule.ErrImageNotFound},
		{"429 は問い合わせられない", http.StatusTooManyRequests, rule.ErrRegistryUnavailable},
		{"500 は問い合わせられない", http.StatusInternalServerError, rule.ErrRegistryUnavailable},
		{"503 は問い合わせられない", http.StatusServiceUnavailable, rule.ErrRegistryUnavailable},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := newFakeRegistry(test, func(writer http.ResponseWriter, request *http.Request) {
				if request.URL.Path == "/v2/" {
					writer.WriteHeader(http.StatusOK)
					return
				}
				writer.WriteHeader(testCase.status)
			})
			// 再試行を1回にして、テストを速くする(本番は、上限時間の中で数回やり直す)
			client := newTestClient(5*time.Second, remote.WithRetryBackoff(remote.Backoff{Steps: 1}))
			_, err := client.Resolve(test.Context(), rule.ImageRef(fake.host()+"/team/app:1.0"), nil)
			if !errors.Is(err, testCase.want) {
				test.Errorf("%v のはずが %v でした", testCase.want, err)
			}
		})
	}
}

// TestClient_ResolveTimeout は、時間切れと接続の失敗が「問い合わせられない」になることを確かめる。
func TestClient_ResolveTimeout(test *testing.T) {
	release := make(chan struct{})
	fake := newFakeRegistry(test, func(_ http.ResponseWriter, request *http.Request) {
		select {
		case <-release:
		case <-request.Context().Done():
		}
	})
	test.Cleanup(func() { close(release) })
	_, err := newTestClient(50*time.Millisecond).Resolve(test.Context(), rule.ImageRef(fake.host()+"/team/app:1.0"), nil)
	if !errors.Is(err, rule.ErrRegistryUnavailable) {
		test.Errorf("時間切れは ErrRegistryUnavailable のはずが %v でした", err)
	}

	closed := httptest.NewServer(http.NotFoundHandler())
	host := strings.TrimPrefix(closed.URL, "http://")
	closed.Close()
	if _, err := newTestClient(time.Second).Resolve(test.Context(), rule.ImageRef(host+"/team/app:1.0"), nil); !errors.Is(err, rule.ErrRegistryUnavailable) {
		test.Errorf("接続の失敗は ErrRegistryUnavailable のはずが %v でした", err)
	}
}

// TestClient_ResolveToken は、認証のトークンを要求するレジストリ(Docker Hub の形)で、トークンを取ってから問い合わせることを確かめる。
func TestClient_ResolveToken(test *testing.T) {
	var tokenRequests atomic.Int32
	var fake *fakeRegistry
	fake = newFakeRegistry(test, func(writer http.ResponseWriter, request *http.Request) {
		switch {
		case request.URL.Path == "/token":
			tokenRequests.Add(1)
			_, _ = writer.Write([]byte(`{"token":"test-token"}`))
		case request.Header.Get("Authorization") != "Bearer test-token":
			writer.Header().Set("Www-Authenticate", `Bearer realm="http://`+fake.host()+`/token",service="registry"`)
			writer.WriteHeader(http.StatusUnauthorized)
		default:
			manifestHandler("application/vnd.oci.image.index.v1+json", indexDigest)(writer, request)
		}
	})
	got, err := newTestClient(5*time.Second).Resolve(test.Context(), rule.ImageRef(fake.host()+"/team/app:1.0"), nil)
	if err != nil || got.String() != fake.host()+"/team/app@"+indexDigest {
		test.Errorf("トークンを取って通るはずが %q、%v でした", got, err)
	}
	if tokenRequests.Load() == 0 {
		test.Error("トークンを取っていません")
	}
}

// TestClient_ResolveInvalid は、イメージの書き方が不正なとき、ErrInvalidImage になり、通信しないことを確かめる。
// digest 付きの書き方も含めて、崩れた名前(foo//bar、-foo など)を断る。
func TestClient_ResolveInvalid(test *testing.T) {
	fake := newFakeRegistry(test, manifestHandler("application/vnd.oci.image.index.v1+json", indexDigest))
	pin := "@" + imageDigest
	images := []string{
		"NGINX", "nginx:", "a b", "nginx@sha256:short",
		"foo//bar" + pin, "-foo" + pin, "foo/" + pin, "../x" + pin, "docker.io/library/../../x" + pin,
		"example.com/foo-" + pin, "_x" + pin, fake.host() + "/foo//bar:1",
	}
	for _, image := range images {
		_, err := newTestClient(time.Second).Resolve(test.Context(), rule.ImageRef(image), nil)
		if !errors.Is(err, rule.ErrInvalidImage) {
			test.Errorf("%q は ErrInvalidImage のはずが %v でした", image, err)
		}
	}
	if fake.queries.Load() != 0 {
		test.Errorf("書き方が不正なら通信しないはずが %d 回通信しました", fake.queries.Load())
	}
}

// TestClient_ResolveValidNames は、正しい書き方(digest 付きも含む)が断られないことを確かめる(上の断る側が厳しすぎないことの確認)。
func TestClient_ResolveValidNames(test *testing.T) {
	pin := "@" + imageDigest
	for _, image := range []string{"nginx" + pin, "library/nginx" + pin, "ghcr.io/org/app" + pin, "localhost:5000/team/app" + pin, "a.b/c-d/e_f.g" + pin} {
		if _, err := newTestClient(time.Second).Resolve(test.Context(), rule.ImageRef(image), nil); err != nil {
			test.Errorf("%q は通るはずが %v でした", image, err)
		}
	}
}

// TestClient_Pinned は、docker.io の省略形が補われ、レジストリの名前から書く形になることを確かめる。
func TestClient_Pinned(test *testing.T) {
	cases := []struct {
		name  string
		image string
		want  string
	}{
		{"nginx は docker.io/library/nginx", "nginx:1.27", "docker.io/library/nginx@" + indexDigest},
		{"library/nginx も同じ", "library/nginx:1.27", "docker.io/library/nginx@" + indexDigest},
		{"組織のイメージは library が付かない", "bitnami/redis:7", "docker.io/bitnami/redis@" + indexDigest},
		{"docker.io を明示しても同じ", "docker.io/library/nginx:1.27", "docker.io/library/nginx@" + indexDigest},
		{"他のレジストリはそのまま", "ghcr.io/org/app:1", "ghcr.io/org/app@" + indexDigest},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			reference, err := name.ParseReference(testCase.image)
			if err != nil {
				test.Fatal(err)
			}
			if got := pinned(reference, indexDigest); got.String() != testCase.want {
				test.Errorf("%s のはずが %s でした", testCase.want, got)
			}
		})
	}
}

// TestClassify_Cancel は、呼び出し側の取り消しも「問い合わせられない」になる(イメージが無いとは言わない)ことを確かめる。
func TestClassify_Cancel(test *testing.T) {
	ctx, cancel := context.WithCancel(test.Context())
	cancel()
	fake := newFakeRegistry(test, manifestHandler("application/vnd.oci.image.index.v1+json", indexDigest))
	if _, err := newTestClient(time.Second).Resolve(ctx, rule.ImageRef(fake.host()+"/team/app:1.0"), nil); !errors.Is(err, rule.ErrRegistryUnavailable) {
		test.Errorf("ErrRegistryUnavailable のはずが %v でした", err)
	}
}
