package controller

import "net/http"

// NewRouter は URL とハンドラーの対応表を作る。
//
//   - GET /healthz は認証なし
//   - /api/ の下は、すべて鍵を確かめてから振り分ける
//   - どれにも当たらないパスは 404(決まったエラーの形で返す)
//
// 各リソースの API は、段階ごとに api に足す(今は Tenant と Workload)。
func NewRouter(health *HealthController, authenticator Authenticator, tenants *TenantController,
	workloads *WorkloadController, instances *InstanceController) http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("POST /api/v1/tenants", tenants.create)
	api.HandleFunc("GET /api/v1/tenants", tenants.list)
	api.HandleFunc("GET /api/v1/tenants/{tenant_id}", tenants.get)
	api.HandleFunc("PATCH /api/v1/tenants/{tenant_id}", tenants.update)
	api.HandleFunc("DELETE /api/v1/tenants/{tenant_id}", tenants.remove)
	api.HandleFunc("POST /api/v1/tenants/{tenant_id}/workloads", workloads.create)
	api.HandleFunc("GET /api/v1/tenants/{tenant_id}/workloads", workloads.list)
	api.HandleFunc("GET /api/v1/workloads/{workload_id}", workloads.get)
	api.HandleFunc("PATCH /api/v1/workloads/{workload_id}", workloads.scale)
	api.HandleFunc("DELETE /api/v1/workloads/{workload_id}", workloads.remove)
	api.HandleFunc("POST /api/v1/workloads/{workload_id}/specs", workloads.deploy)
	api.HandleFunc("POST /api/v1/workloads/{workload_id}/rollback", workloads.rollback)
	api.HandleFunc("POST /api/v1/workloads/{workload_id}/restart", workloads.restart)
	api.HandleFunc("GET /api/v1/workloads/{workload_id}/specs", workloads.listSpecs)
	api.HandleFunc("GET /api/v1/workloads/{workload_id}/specs/{version}", workloads.getSpec)
	api.HandleFunc("GET /api/v1/workloads/{workload_id}/instances", instances.list)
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
