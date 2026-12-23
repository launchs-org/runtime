package controller

import (
	"net/http"

	"github.com/launchs-org/runner/base/web"
)

// Feature は、自分の API の一覧を持つ機能(volume/controller など)。
// router は中身を知らずに並べるだけなので、機能の API を足しても、ここは変わらない。
type Feature interface {
	Routes() []web.Route
}

// NewRouter は URL とハンドラーの対応表を作る。
//
//   - GET /healthz は認証なし
//   - /api/ の下は、すべて鍵を確かめてから、鍵の種類ごとの対応表で振り分ける(Workload の鍵は access.go)
//   - どれにも当たらないパスは 404(決まったエラーの形で返す)
//
// API の一覧は、機能ごとの controller(Feature)が持つ。
func NewRouter(health *HealthController, access Access, features []Feature) http.Handler {
	api := http.NewServeMux()
	for _, feature := range features {
		for _, route := range feature.Routes() {
			api.HandleFunc(route.Pattern, route.Handler)
		}
	}
	api.HandleFunc("/", notFound)

	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", health.handle)
	root.Handle("/api/", access.requireAuth(api, access.workloadKeyRoutes(features)))
	root.HandleFunc("/", notFound)
	return root
}

// notFound は知らないパスに 404 を返す。
// net/http の既定の 404 は文字だけなので、PaaS が他のエラーと同じ形で扱えるようにする。
func notFound(writer http.ResponseWriter, _ *http.Request) {
	web.WriteError(writer, http.StatusNotFound, web.CodeNotFound, "そのパスはありません")
}
