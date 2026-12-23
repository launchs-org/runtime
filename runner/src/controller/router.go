package controller

import "net/http"

// Controllers は、/api/ の下を担当する controller の一式。引数が増えすぎないよう、まとめて渡す。
type Controllers struct {
	Tenants   *TenantController
	Workloads *WorkloadController
	Instances *InstanceController
	Logs      *LogController
	History   *HistoryController
	Volumes   *VolumeController
	Routes    *RouteController
}

// NewRouter は URL とハンドラーの対応表を作る。
//
//   - GET /healthz は認証なし
//   - /api/ の下は、すべて鍵を確かめてから、鍵の種類ごとの対応表で振り分ける(Workload の鍵は access.go)
//   - どれにも当たらないパスは 404(決まったエラーの形で返す)
//
// 各リソースの API は、段階ごとに api に足す(今は Tenant と Workload)。
func NewRouter(health *HealthController, access Access, controllers Controllers) http.Handler {
	tenants, workloads, instances, logs := controllers.Tenants, controllers.Workloads, controllers.Instances, controllers.Logs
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
	api.HandleFunc("GET /api/v1/workloads/{workload_id}/events", controllers.History.listEvents)
	api.HandleFunc("GET /api/v1/workloads/{workload_id}/instance-exits", controllers.History.listExits)
	api.HandleFunc("GET /api/v1/workloads/{workload_id}/logs", logs.listByWorkload)
	api.HandleFunc("GET /api/v1/tenants/{tenant_id}/logs", logs.listByTenant)
	volumes := controllers.Volumes
	api.HandleFunc("POST /api/v1/tenants/{tenant_id}/volumes", volumes.create)
	api.HandleFunc("GET /api/v1/tenants/{tenant_id}/volumes", volumes.list)
	api.HandleFunc("GET /api/v1/volumes/{volume_id}", volumes.get)
	api.HandleFunc("PATCH /api/v1/volumes/{volume_id}", volumes.resize)
	api.HandleFunc("DELETE /api/v1/volumes/{volume_id}", volumes.remove)
	routes := controllers.Routes
	api.HandleFunc("POST /api/v1/tenants/{tenant_id}/routes", routes.create)
	api.HandleFunc("GET /api/v1/tenants/{tenant_id}/routes", routes.list)
	api.HandleFunc("GET /api/v1/routes/{route_id}", routes.get)
	api.HandleFunc("PATCH /api/v1/routes/{route_id}", routes.retarget)
	api.HandleFunc("DELETE /api/v1/routes/{route_id}", routes.remove)
	api.HandleFunc("/", notFound)

	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", health.handle)
	root.Handle("/api/", access.requireAuth(api, access.workloadKeyRoutes(controllers)))
	root.HandleFunc("/", notFound)
	return root
}

// notFound は知らないパスに 404 を返す。
// net/http の既定の 404 は文字だけなので、PaaS が他のエラーと同じ形で扱えるようにする。
func notFound(writer http.ResponseWriter, _ *http.Request) {
	writeError(writer, http.StatusNotFound, codeNotFound, "そのパスはありません")
}
