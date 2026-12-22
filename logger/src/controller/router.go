package controller

import "net/http"

// NewRouter は URL とハンドラーの対応表を作る。
//
//   - GET /healthz は認証なし
//   - POST /ingest は、ハンドラーの中で鍵を確かめる(本文を読む前に確かめるため)
//   - どれにも当たらないパスは 404(決まったエラーの形で返す)
func NewRouter(health *HealthController, ingest *IngestController) http.Handler {
	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", health.handle)
	root.HandleFunc("POST /ingest", ingest.handle)
	root.HandleFunc("/", notFound)
	return root
}

// notFound は知らないパスに 404 を返す。
func notFound(writer http.ResponseWriter, _ *http.Request) {
	writeError(writer, http.StatusNotFound, codeNotFound, "そのパスはありません")
}
