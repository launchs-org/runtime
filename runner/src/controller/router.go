package controller

import "net/http"

// NewRouter は URL とハンドラーの対応表を作る。
//
//   - GET /healthz は認証なし
//   - /api/ の下は、すべて鍵を確かめてから振り分ける
//   - どれにも当たらないパスは 404(決まったエラーの形で返す)
//
// 各リソースの API(Tenant など)は、段階 1 以降で api に足す。
func NewRouter(health *HealthController, authenticator Authenticator) http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("/", notFound)

	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", health.handle)
	root.Handle("/api/", requireAuth(authenticator, api))
	root.HandleFunc("/", notFound)
	return root
}

// notFound は知らないパスに 404 を返す。
// net/http の既定の 404 は文字だけなので、PaaS が他のエラーと同じ形で扱えるようにする。
func notFound(writer http.ResponseWriter, _ *http.Request) {
	writeError(writer, http.StatusNotFound, codeNotFound, "そのパスはありません")
}
