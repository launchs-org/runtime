package controller

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/launchs-org/runner/base/web"
)

// healthTimeout は /healthz で DB と Kubernetes の応答を待つ上限。
// 監視(Docker の healthcheck など)が待ち続けないように短くする。
const healthTimeout = 3 * time.Second

// DatabasePinger は DB に接続できるかを確かめる。
type DatabasePinger interface {
	Ping(ctx context.Context) error
}

// ClusterPinger は Kubernetes に接続できるか(認証と権限が正しいか)を確かめる。
type ClusterPinger interface {
	Ping(ctx context.Context) error
}

// HealthController は GET /healthz を担当する。
// 業務の手順は無いので、service を通さずに DB と Kubernetes を直接確かめる。
type HealthController struct {
	database DatabasePinger
	cluster  ClusterPinger
}

// NewHealthController は HealthController を作る。
func NewHealthController(database DatabasePinger, cluster ClusterPinger) *HealthController {
	return &HealthController{database: database, cluster: cluster}
}

// handle は DB と Kubernetes に接続できれば 200、できなければ 503 を返す。認証は要らない。
func (ctrl *HealthController) handle(writer http.ResponseWriter, request *http.Request) {
	ctx, cancel := context.WithTimeout(request.Context(), healthTimeout)
	defer cancel()

	if err := ctrl.database.Ping(ctx); err != nil {
		// 原因はログにだけ出す(認証なしで呼べる API なので、中の様子を応答に出さない)
		slog.WarnContext(ctx, "DB に接続できません", "error", err)
		web.WriteError(writer, http.StatusServiceUnavailable, web.CodeDatabaseUnavailable, "DB に接続できません")
		return
	}
	if err := ctrl.cluster.Ping(ctx); err != nil {
		slog.WarnContext(ctx, "Kubernetes に接続できません", "error", err)
		web.WriteError(writer, http.StatusServiceUnavailable, web.CodeClusterUnavailable, "Kubernetes に接続できません")
		return
	}
	web.WriteJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
}
