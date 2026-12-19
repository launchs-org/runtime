package controller

import (
	"context"
	"net/http"
	"strings"

	"github.com/launchs-org/runner/model"
)

// Authenticator は送られた鍵を確かめる(service.AuthService)。
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (model.Principal, error)
}

// principalContextKey は context に呼び出し元を入れるときの鍵。
// 他のパッケージの値とぶつからないよう、外から作れない型にする。
// 取り出す関数は、権限を確かめる API ができる段階 1 で足す。
type principalContextKey struct{}

// requireAuth は Authorization: Bearer <鍵> を確かめ、通れば呼び出し元を context に入れて next を呼ぶ。
// 鍵が無いか正しくなければ 401 を返す。
func requireAuth(authenticator Authenticator, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		token, found := bearerToken(request.Header.Get("Authorization"))
		if !found {
			unauthorized(writer)
			return
		}
		principal, err := authenticator.Authenticate(request.Context(), token)
		if err != nil {
			unauthorized(writer)
			return
		}
		ctx := context.WithValue(request.Context(), principalContextKey{}, principal)
		next.ServeHTTP(writer, request.WithContext(ctx))
	})
}

// bearerToken は Authorization ヘッダーから鍵を取り出す。形が違えば found が false。
func bearerToken(header string) (token string, found bool) {
	scheme, value, ok := strings.Cut(header, " ")
	// 方式の名前は大文字と小文字を区別しない(RFC 9110)
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	value = strings.TrimSpace(value)
	return value, value != ""
}

// unauthorized は 401 を返す。鍵が無いのか違うのかは、手がかりを与えないよう区別しない。
func unauthorized(writer http.ResponseWriter) {
	// どの方式で認証すればよいかを伝える(RFC 9110)
	writer.Header().Set("WWW-Authenticate", `Bearer realm="launchs"`)
	writeError(writer, http.StatusUnauthorized, codeUnauthorized, "Authorization: Bearer <鍵> を正しく付けてください")
}
