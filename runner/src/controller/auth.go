package controller

import (
	"context"
	"net/http"

	"github.com/launchs-org/runner/base/auth"
	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/shared/httpauth"
)

// Authenticator は送られた鍵を確かめる(api_key/service の AuthService)。
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (auth.Principal, error)
}

// principalContextKey は context に呼び出し元を入れるときの鍵。
// 他のパッケージの値とぶつからないよう、外から作れない型にする。
type principalContextKey struct{}

// principalFrom は、context から呼び出し元を取り出す。入っていなければ、何もできない呼び出し元になる。
func principalFrom(ctx context.Context) auth.Principal {
	principal, _ := ctx.Value(principalContextKey{}).(auth.Principal) // 無ければゼロ値で、どの権限も持たない
	return principal
}

// bearerToken は、要求の Authorization ヘッダーから鍵を取り出す。
func bearerToken(request *http.Request) (string, bool) {
	return httpauth.BearerToken(request.Header.Get("Authorization"))
}

// unauthorized は 401 を返す。鍵が無いのか違うのかは、手がかりを与えないよう区別しない。
func unauthorized(writer http.ResponseWriter) {
	// どの方式で認証すればよいかを伝える(RFC 9110)
	writer.Header().Set("WWW-Authenticate", `Bearer realm="launchs"`)
	web.WriteError(writer, http.StatusUnauthorized, web.CodeUnauthorized, "Authorization: Bearer <鍵> を正しく付けてください")
}
