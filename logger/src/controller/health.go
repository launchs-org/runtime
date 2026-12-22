package controller

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// healthTimeout は /healthz で DB の応答を待つ上限。監視が待ち続けないように短くする。
const healthTimeout = 3 * time.Second

// DatabasePinger は DB に接続できるかを確かめる。
type DatabasePinger interface {
	Ping(ctx context.Context) error
}

// HealthController は GET /healthz を担当する。
// 業務の手順は無いので、service を通さずに DB を直接確かめる。logger は Kubernetes を使わないので、DB だけ確かめる。
type HealthController struct {
	database DatabasePinger
}

// NewHealthController は HealthController を作る。
func NewHealthController(database DatabasePinger) *HealthController {
	return &HealthController{database: database}
}

// handle は DB に接続できれば 200、できなければ 503 を返す。認証は要らない。
func (ctrl *HealthController) handle(writer http.ResponseWriter, request *http.Request) {
	ctx, cancel := context.WithTimeout(request.Context(), healthTimeout)
	defer cancel()
	if err := ctrl.database.Ping(ctx); err != nil {
		// 原因はログにだけ出す(認証なしで呼べるので、中の様子を応答に出さない)
		slog.WarnContext(ctx, "DB に接続できません", "error", err)
		writeError(writer, http.StatusServiceUnavailable, codeDatabaseUnavailable, "DB に接続できません")
		return
	}
	writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
}
