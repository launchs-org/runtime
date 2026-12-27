package registry

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"

	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// TestGuard_Check は、公開のアドレスだけを許し、内部のアドレスと、IPv4 を別の形で書いたものを断ることを確かめる。
func TestGuard_Check(test *testing.T) {
	cases := []struct {
		name    string
		address string
		allowed bool
	}{
		{"公開の IPv4", "93.184.216.34:443", true},
		{"公開の IPv6", "[2606:2800:220:1:248:1893:25c8:1946]:443", true},
		{"ループバック", "127.0.0.1:5000", false},
		{"ループバックの別の値", "127.8.9.10:5000", false},
		{"IPv6 のループバック", "[::1]:5000", false},
		{"0.0.0.0", "0.0.0.0:80", false},
		{"0.0.0.0/8 の中", "0.1.2.3:80", false},
		{"プライベート 10/8", "10.1.2.3:80", false},
		{"プライベート 172.16/12", "172.16.0.1:80", false},
		{"172.15 は公開", "172.15.0.1:80", true},
		{"172.32 は公開", "172.32.0.1:80", true},
		{"プライベート 192.168/16", "192.168.1.1:80", false},
		{"リンクローカル(クラウドのメタデータ)", "169.254.169.254:80", false},
		{"CGNAT 100.64/10 の始まり", "100.64.0.1:80", false},
		{"CGNAT 100.64/10 の終わり", "100.127.255.254:80", false},
		{"100.63 は公開", "100.63.0.1:80", true},
		{"100.128 は公開", "100.128.0.1:80", true},
		{"198.18/15", "198.18.0.1:80", false},
		{"198.19/15 の終わり", "198.19.255.255:80", false},
		{"ドキュメント用 192.0.2/24", "192.0.2.1:80", false},
		{"マルチキャスト", "224.0.0.1:80", false},
		{"予約 240/4", "240.0.0.1:80", false},
		{"ブロードキャスト", "255.255.255.255:80", false},
		{"IPv4 を IPv6 の形で書いたループバック", "[::ffff:127.0.0.1]:80", false},
		{"IPv4 を IPv6 の形で書いたプライベート", "[::ffff:10.0.0.1]:80", false},
		{"IPv4 を IPv6 の形で書いたメタデータ", "[::ffff:169.254.169.254]:80", false},
		{"IPv4 を IPv6 の形で書いた公開のアドレスは、公開として扱う", "[::ffff:93.184.216.34]:80", true},
		{"NAT64 でメタデータを指す", "[64:ff9b::a9fe:a9fe]:80", false},
		{"NAT64 で 127.0.0.1 を指す", "[64:ff9b::7f00:1]:80", false},
		{"6to4 でプライベートを指す", "[2002:0a00:0001::1]:80", false},
		{"6to4 で公開を指しても、6to4 全体を断る", "[2002:5db8:d822::1]:80", false},
		{"ユニークローカル fc00::/7", "[fd00::1]:80", false},
		{"リンクローカル fe80::/10", "[fe80::1]:80", false},
		{"IPv6 のマルチキャスト", "[ff02::1]:80", false},
		{"IPv6 の未指定", "[::]:80", false},
		{"IPv4 互換の ::a.b.c.d", "[::7f00:1]:80", false},
		{"Teredo", "[2001:0:4136:e378:8000:63bf:3fff:fdd2]:80", false},
		{"ドキュメント用の IPv6", "[2001:db8::1]:80", false},
		{"サイトローカル fec0::/10", "[fec0::1]:80", false},
		{"2000::/3 の外(::ffff:0:7f00:1)", "[::ffff:0:7f00:1]:80", false},
		{"NAT64 でループバック(64:ff9b::7f00:1)", "[64:ff9b::7f00:1]:80", false},
		{"3fff::/20(ドキュメント用)", "[3fff::1]:80", false},
		{"3fff:1000::1 は 3fff::/20 の外なので公開", "[3fff:1000::1]:80", true},
		{"公開の IPv6(2606:4700::1111)", "[2606:4700::1111]:443", true},
		{"2001::/23(IETF 用)", "[2001:1::1]:80", false},
		{"2001:4860 は公開", "[2001:4860:4860::8888]:443", true},
		{"ゾーン付きのリンクローカル", "[fe80::1%eth0]:80", false},
		{"アドレスとして読めない", "example.com:80", false},
		{"ポートが無い", "93.184.216.34", false},
	}
	guard := NewGuard(nil)
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			err := guard.Check(testCase.address)
			if testCase.allowed != (err == nil) {
				test.Errorf("許すかが %v のはずが %v でした", testCase.allowed, err)
			}
			if err != nil && !errors.Is(err, errBlockedAddress) {
				test.Errorf("errBlockedAddress のはずが %v でした", err)
			}
		})
	}
}

// TestGuard_Allowed は、環境変数で足した範囲だけが、内部のアドレスでも通ることを確かめる。
func TestGuard_Allowed(test *testing.T) {
	guard := NewGuard([]netip.Prefix{netip.MustParsePrefix("10.20.0.0/16"), netip.MustParsePrefix("fd00::/8")})
	cases := []struct {
		address string
		allowed bool
	}{
		{"10.20.1.1:5000", true},
		{"10.21.0.1:5000", false},
		{"10.19.255.255:5000", false},
		{"[fd00::5]:5000", true},
		{"[fe80::1]:5000", false},
		{"[::ffff:10.20.1.1]:5000", true},
		{"127.0.0.1:5000", false},
	}
	for _, testCase := range cases {
		if err := guard.Check(testCase.address); testCase.allowed != (err == nil) {
			test.Errorf("%s: 許すかが %v のはずが %v でした", testCase.address, testCase.allowed, err)
		}
	}
}

// TestGuard_NoProxy は、環境変数のプロキシを使わない通信路であることを確かめる(プロキシ経由だと、接続先の確認が効かない)。
func TestGuard_NoProxy(test *testing.T) {
	transport, ok := NewGuard(nil).Transport().(*http.Transport)
	if !ok || transport.Proxy != nil {
		test.Errorf("Proxy は nil のはずが %+v でした", transport)
	}
}

// TestClient_ResolveBlocked は、許していない宛先には、通信が届く前に断ることを確かめる(直接の IP、localhost)。
func TestClient_ResolveBlocked(test *testing.T) {
	fake := newFakeRegistry(test, manifestHandler("application/vnd.oci.image.index.v1+json", indexDigest))
	port := fake.host()[strings.LastIndex(fake.host(), ":")+1:]
	client := NewClient(2*time.Second, NewGuard(nil), remote.WithRetryBackoff(remote.Backoff{Steps: 1}))
	for _, host := range []string{"127.0.0.1:" + port, "localhost:" + port, "[::1]:" + port} {
		_, err := client.Resolve(test.Context(), rule.ImageRef(host+"/team/app:1.0"), nil)
		if !errors.Is(err, rule.ErrRegistryUnavailable) {
			test.Errorf("%s は ErrRegistryUnavailable のはずが %v でした", host, err)
		}
		if err != nil && strings.Contains(err.Error(), "127.0.0.1") {
			test.Errorf("エラーの文に宛先の IP を入れない: %v", err)
		}
	}
	if fake.queries.Load() != 0 {
		test.Errorf("許していない宛先には通信しないはずが %d 回通信しました", fake.queries.Load())
	}
}

// secondLoopbackServer は、127.0.0.2 で待ち受ける偽物のサーバーを立てる(許した 127.0.0.1 とは別の宛先にするため)。
func secondLoopbackServer(test *testing.T, handler http.HandlerFunc) (*httptest.Server, *int) {
	test.Helper()
	listener, err := (&net.ListenConfig{}).Listen(test.Context(), "tcp", "127.0.0.2:0")
	if err != nil {
		test.Skipf("127.0.0.2 で待ち受けられません: %v", err)
	}
	hits := new(int)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		*hits++
		handler(writer, request)
	}))
	server.Listener = listener
	server.Start()
	test.Cleanup(server.Close)
	return server, hits
}

// onlyFirstLoopback は、127.0.0.1 だけを許した Client を作る(127.0.0.2 は断る)。
func onlyFirstLoopback() *Client {
	guard := NewGuard([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")})
	return NewClient(2*time.Second, guard, remote.WithRetryBackoff(remote.Backoff{Steps: 1}))
}

// TestClient_ResolveRedirectBlocked は、許した宛先から、許していない宛先へリダイレクトされても、断ることを確かめる。
func TestClient_ResolveRedirectBlocked(test *testing.T) {
	target, hits := secondLoopbackServer(test, manifestHandler("application/vnd.oci.image.index.v1+json", indexDigest))
	fake := newFakeRegistry(test, func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/v2/" {
			writer.WriteHeader(http.StatusOK)
			return
		}
		// 許していない宛先へのリダイレクトを、わざと返す偽物(open redirect の確認そのもの)
		writer.Header().Set("Location", target.URL+request.URL.Path)
		writer.WriteHeader(http.StatusFound)
	})
	_, err := onlyFirstLoopback().Resolve(test.Context(), rule.ImageRef(fake.host()+"/team/app:1.0"), nil)
	if !errors.Is(err, rule.ErrRegistryUnavailable) {
		test.Errorf("ErrRegistryUnavailable のはずが %v でした", err)
	}
	if *hits != 0 {
		test.Errorf("リダイレクト先には届かないはずが %d 回届きました", *hits)
	}
}

// TestClient_ResolveTokenRealmBlocked は、認証の取得先(realm)が許していない宛先でも、断ることを確かめる。
func TestClient_ResolveTokenRealmBlocked(test *testing.T) {
	realm, hits := secondLoopbackServer(test, func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(`{"token":"t"}`))
	})
	fake := newFakeRegistry(test, func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/v2/" || request.Header.Get("Authorization") == "" {
			writer.Header().Set("Www-Authenticate", `Bearer realm="`+realm.URL+`/token",service="registry"`)
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		manifestHandler("application/vnd.oci.image.index.v1+json", indexDigest)(writer, request)
	})
	_, err := onlyFirstLoopback().Resolve(test.Context(), rule.ImageRef(fake.host()+"/team/app:1.0"), nil)
	if err == nil {
		test.Error("realm が許していない宛先なら失敗するはずです")
	}
	if *hits != 0 {
		test.Errorf("realm には届かないはずが %d 回届きました", *hits)
	}
}

// TestClient_ResolveAllowedRange は、許した範囲の宛先なら通り、範囲の外は断ることを確かめる。
func TestClient_ResolveAllowedRange(test *testing.T) {
	_, hits := secondLoopbackServer(test, manifestHandler("application/vnd.oci.image.index.v1+json", indexDigest))
	fake := newFakeRegistry(test, manifestHandler("application/vnd.oci.image.index.v1+json", indexDigest))
	if _, err := onlyFirstLoopback().Resolve(test.Context(), rule.ImageRef(fake.host()+"/team/app:1.0"), nil); err != nil {
		test.Errorf("許した宛先は通るはずが %v でした", err)
	}
	if *hits != 0 {
		test.Error("許していない 127.0.0.2 には通信していないはずです")
	}
}

// TestClient_ResolveErrorText は、レジストリの応答の本文が、エラーの文に入らないことを確かめる(HTTP の番号と種類だけ)。
func TestClient_ResolveErrorText(test *testing.T) {
	const body = "SECRET-BODY-FROM-REGISTRY"
	cases := []struct {
		name   string
		status int
		want   error
		text   string
	}{
		{"404 の本文", http.StatusNotFound, rule.ErrImageNotFound, "HTTP 404"},
		{"401 の本文", http.StatusUnauthorized, rule.ErrImageNotFound, "HTTP 401"},
		{"500 の本文", http.StatusInternalServerError, rule.ErrRegistryUnavailable, "HTTP 500"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := newFakeRegistry(test, func(writer http.ResponseWriter, request *http.Request) {
				if request.URL.Path == "/v2/" {
					writer.WriteHeader(http.StatusOK)
					return
				}
				writer.WriteHeader(testCase.status)
				_, _ = writer.Write([]byte(`{"errors":[{"code":"X","message":"` + body + `"}]}`))
			})
			client := newTestClient(2*time.Second, remote.WithRetryBackoff(remote.Backoff{Steps: 1}))
			_, err := client.Resolve(test.Context(), rule.ImageRef(fake.host()+"/team/app:1.0"), nil)
			if !errors.Is(err, testCase.want) {
				test.Fatalf("%v のはずが %v でした", testCase.want, err)
			}
			if strings.Contains(err.Error(), body) || !strings.Contains(err.Error(), testCase.text) {
				test.Errorf("本文は入れず、%q は入れるはずが %q でした", testCase.text, err.Error())
			}
		})
	}
}
