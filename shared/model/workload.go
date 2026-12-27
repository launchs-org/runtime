package model

// WorkloadID は Workload の ID(UUID v7 の文字列)。runner が発行する。
type WorkloadID string

// String は ID の文字列を返す。
func (id WorkloadID) String() string {
	return string(id)
}

// WorkloadType は Workload の種類。
type WorkloadType string

const (
	// WorkloadTypeLongRunning は、動かし続ける Workload(Deployment で動かす)。
	WorkloadTypeLongRunning WorkloadType = "long_running"
	// WorkloadTypeJob は、1回実行して終わる Workload(Job で動かす)。
	WorkloadTypeJob WorkloadType = "job"
)

// Workload の status 列に書く値(watcher が書く)。削除中(deleting)は、status ではなく delete_requested_at で表す。
const (
	// WorkloadStatusProgressing は、台数がそろうのを待っている。
	WorkloadStatusProgressing = "progressing"
	// WorkloadStatusRunning は、全台が今の版で使える状態。
	WorkloadStatusRunning = "running"
	// WorkloadStatusDegraded は、失敗している(段階 3 で判断する)。
	WorkloadStatusDegraded = "degraded"
	// WorkloadStatusStopped は、count が 0 で、Pod が残っていない。
	WorkloadStatusStopped = "stopped"
	// WorkloadStatusSucceeded は、job が成功して終わった。
	WorkloadStatusSucceeded = "succeeded"
	// WorkloadStatusFailed は、job が失敗して終わった。
	WorkloadStatusFailed = "failed"
	// WorkloadStatusPending は、順番を待っているパイプラインの step。API で返すだけで、DB には書かない(status が NULL)。
	WorkloadStatusPending = "pending"
	// WorkloadStatusSkipped は、前の step の失敗か、全体の時間切れで、実行しないパイプラインの step。
	WorkloadStatusSkipped = "skipped"
)

// OwnedBy は、Kubernetes のものの印(ラベル)が、実行基盤が作った、この Workload のものを示すかを返す。
// 自分のものとは、managed-by と workload-id の両方が合うもの。同じ名前でも、合わないものは、
// 他の誰かのものなので、触らず、消えたものとして扱わない。reconciler、watcher、runner が同じ判定を使う。
func (id WorkloadID) OwnedBy(labels map[string]string) bool {
	return labels[LabelManagedBy] == ManagedByValue && labels[LabelWorkloadID] == id.String()
}

// Workload の reasons の code(runner の API と同じ文字列。watcher が書き、runner が返す)。
// 大事な順(待っても直らない理由 → 上限超過や空きノードが無い → イメージが取れない → すぐ落ちる)に並べてある。
const (
	// ReasonInvalidImageName は、イメージの名前が正しくない。
	ReasonInvalidImageName = "invalid_image_name"
	// ReasonCreateContainerConfigError は、コンテナの設定を作れない(ConfigMap や Secret が読めないなど)。
	ReasonCreateContainerConfigError = "create_container_config_error"
	// ReasonOOMKilled は、メモリの上限を超えて終了した。
	ReasonOOMKilled = "oom_killed"
	// ReasonQuotaExceeded は、Tenant の上限を超えて Instance を作れない。
	ReasonQuotaExceeded = "quota_exceeded"
	// ReasonUnschedulable は、置けるノードが無い。
	ReasonUnschedulable = "unschedulable"
	// ReasonCreateFailed は、上限超過以外の理由で Instance を作れない。
	ReasonCreateFailed = "create_failed"
	// ReasonEvicted は、一時的なディスクの超過などで追い出された。
	ReasonEvicted = "evicted"
	// ReasonImagePullFailed は、イメージを取れない。
	ReasonImagePullFailed = "image_pull_failed"
	// ReasonCrashLoop は、起動してすぐ落ちる。
	ReasonCrashLoop = "crash_loop"
	// ReasonReadinessFailed は、起動しているが、readiness が通らない。
	ReasonReadinessFailed = "readiness_failed"
	// ReasonDeployTimeout は、deploy_timeout_seconds の間に、反映が終わらなかった。
	ReasonDeployTimeout = "deploy_timeout"
	// ReasonJobTimeout は、job が timeout_seconds を超えた。
	ReasonJobTimeout = "job_timeout"
	// ReasonJobFailed は、job がやり直しても成功しなかったか、実行の途中で Job が無くなった。
	ReasonJobFailed = "job_failed"
	// ReasonMigrationFailed は、実行基盤の更新に伴う置き換え(作り方の移行)に失敗した。reconciler の migrate-manifests だけが書く。
	ReasonMigrationFailed = "migration_failed"
	// ReasonInstancesUnavailable は、反映の後に、使える Instance が count に足りない状態が 60 秒続いた。
	ReasonInstancesUnavailable = "instances_unavailable"
)

// ReasonOrder は、reasons の並び順(大事な順)。watcher が並べ、同じ code を1つにまとめるときに使う。
func ReasonOrder() []string {
	return []string{
		ReasonInvalidImageName, ReasonCreateContainerConfigError, ReasonOOMKilled, ReasonQuotaExceeded, ReasonUnschedulable,
		ReasonCreateFailed, ReasonEvicted, ReasonImagePullFailed, ReasonCrashLoop, ReasonReadinessFailed,
		ReasonDeployTimeout, ReasonInstancesUnavailable, ReasonJobTimeout, ReasonJobFailed,
	}
}

// VolumeID は Volume の ID(UUID v7)。
type VolumeID string

// String は ID の文字列を返す。
func (id VolumeID) String() string {
	return string(id)
}

// OwnedBy は、Kubernetes のものの印が、実行基盤が作った、この Volume のものを示すかを返す。
func (id VolumeID) OwnedBy(labels map[string]string) bool {
	return labels[LabelManagedBy] == ManagedByValue && labels[LabelVolumeID] == id.String()
}

// MountRecord は、Spec の mounts の1項目(DB の spec_mounts の1行)。
type MountRecord struct {
	Volume   string `json:"volume"` // Volume の name
	Path     string `json:"path"`
	ReadOnly bool   `json:"read_only"`
	Shared   bool   `json:"shared"` // 指している Volume が共有か(反映するときに、Volume の表から補う)
}
