package model

// Kubernetes のものに付けるラベルと注釈(dev-docs/database.md の「Kubernetes のラベル」)。
// DB の行と Kubernetes のものを結び、実行基盤が作ったものを見分けるために、全サービスが同じ文字列を使う。
const (
	// LabelManagedBy は、実行基盤が作ったものの印。DB に行が無いものを消す対象を決めるのに使う。
	LabelManagedBy = "app.kubernetes.io/managed-by"
	// ManagedByValue は LabelManagedBy の値。
	ManagedByValue = "runner"
	// LabelTenantID は、Tenant の ID(tenants.id)。
	LabelTenantID = "launchs.org/tenant-id"
	// LabelWorkloadID は、Workload の ID(workloads.id)。Workload のもの(Deployment、Pod、Service など)に付け、selector にも使う。
	LabelWorkloadID = "launchs.org/workload-id"
	// LabelSpecVersion は、Spec の版(specs.version)。Pod のひな形と、版ごとの ConfigMap と Secret に付ける。
	LabelSpecVersion = "launchs.org/spec-version"
	// LabelVolumeID は、Volume の ID(volumes.id)。PVC に付ける。
	LabelVolumeID = "launchs.org/volume-id"
	// LabelRouteID は、Route の ID(routes.id)。Ingress に付ける。
	LabelRouteID = "launchs.org/route-id"
	// AnnotationRouteGeneration は、Ingress に付ける、反映した Route の世代(routes.generation)。
	// watcher は、これが DB の値と同じときだけ、今の向け先が反映されたとみなす。
	AnnotationRouteGeneration = "launchs.org/route-generation"
	// AnnotationResizeError は、PVC の容量を増やすのを Kubernetes に断られた理由。reconciler が付け、watcher が reason にする
	// (reconciler は DB の状態の列を書かないため)。
	AnnotationResizeError = "launchs.org/resize-error"
	// AnnotationManifestHash は、Kubernetes に送った manifest のハッシュ。
	// Kubernetes が書き足す既定値に影響されずに、作り方が変わったかを比べるために付ける。
	AnnotationManifestHash = "launchs.org/manifest-hash"
	// AnnotationServingPorts は、Deployment に付ける、最後に入れ替えが終わった版が受けていたポート(`t80,u53` の形)。
	// 入れ替えの途中や失敗が続く間も、Service が古い版のポートを忘れないために、今の Service からは読まずに、ここに持つ。
	AnnotationServingPorts = "launchs.org/serving-ports"
	// AnnotationRestartGeneration は、Pod のひな形に付ける、再起動を指示した回数(workloads.restart_generation)。
	// 値が変わるとひな形が変わり、ローリング更新で順に入れ替わる(kubectl rollout restart と同じ仕組み)。
	// watcher は、これが DB の値と同じ Pod だけを「入れ替わった」とみなす。
	AnnotationRestartGeneration = "launchs.org/restart-generation"
	// LabelPodSecurityEnforce は、Pod Security の強制の水準を指定する namespace のラベル。
	LabelPodSecurityEnforce = "pod-security.kubernetes.io/enforce"
	// TenantObjectName は、Tenant の namespace の中に作る NetworkPolicy と ResourceQuota の名前。
	// namespace ごとに1つずつなので固定にし、reconciler が作ったものを、watcher が同じ名前で探す。
	TenantObjectName = "launchs-tenant"
	// PodSecurityBaseline は、特権コンテナや hostPath を拒否する水準。
	PodSecurityBaseline = "baseline"
)
