package model

// ProbeRecord は、DB の specs.health_check(jsonb)の、1つの確認(readiness か liveness)。
// runner が検証して書き、reconciler が probe にするので、形をここに1つだけ置く。
// 種類(http、tcp、command)で使わない項目は、空のまま持つ。
type ProbeRecord struct {
	Type                string   `json:"type"`
	Port                string   `json:"port,omitempty"`
	Path                string   `json:"path,omitempty"`
	Command             []string `json:"command,omitempty"`
	InitialDelaySeconds int      `json:"initial_delay_seconds"`
	PeriodSeconds       int      `json:"period_seconds"`
	TimeoutSeconds      int      `json:"timeout_seconds"`
	FailureThreshold    int      `json:"failure_threshold"`
}

// HealthCheckRecord は、DB の specs.health_check(jsonb)。省かれた確認は nil。
type HealthCheckRecord struct {
	Readiness *ProbeRecord `json:"readiness,omitempty"`
	Liveness  *ProbeRecord `json:"liveness,omitempty"`
}

// 確認の種類(ProbeRecord の Type)。
const (
	// ProbeTypeHTTP は、パスへの GET で確かめる。
	ProbeTypeHTTP = "http"
	// ProbeTypeTCP は、ポートへの TCP 接続で確かめる。
	ProbeTypeTCP = "tcp"
	// ProbeTypeCommand は、コンテナの中でコマンドを実行して確かめる。
	ProbeTypeCommand = "command"
)

// MinDeployTimeoutSeconds は、deploy_timeout_seconds の下限。
// 10 秒続けて準備できてから成功とみなす(minReadySeconds)ことに、イメージの取得、起動、反映と確認の間隔が加わるので、
// これより短いと、正しい版でも時間切れになる。runner が受け付けるときの下限で、watcher は、これより短い前の版を、この値とみなす。
const MinDeployTimeoutSeconds = 30

// EffectiveReadiness は、実際に使う readiness を返す。
// 省かれていれば、番号が一番小さい http か tcp のポートへの TCP 接続にする。ポートが無ければ nil(確かめない)。
// 「最初のポート」にしないのは、ポートの並び順だけで中身が変わらないようにするため(並び順は比べない決まり)。
// 番号が同じ http と tcp は、同じ TCP の番号を2つ持てない(作るときに断る)ので、一番小さい番号は1つに決まる。
// runner が比べるときと、reconciler が manifest を作るときが、同じ決め方を使う。
func EffectiveReadiness(health *HealthCheckRecord, ports []PortRecord) *ProbeRecord {
	if health != nil && health.Readiness != nil {
		return health.Readiness
	}
	var chosen *PortRecord
	for index := range ports {
		port := &ports[index]
		if Protocol(port.Protocol).Transport() != "tcp" {
			continue
		}
		if chosen == nil || port.Port < chosen.Port {
			chosen = port
		}
	}
	if chosen == nil {
		return nil
	}
	// 値は Kubernetes の既定値と同じにする(Spec に書かれた確認の、省いたときの値と同じ)
	return &ProbeRecord{Type: ProbeTypeTCP, Port: chosen.Name, PeriodSeconds: 10, TimeoutSeconds: 1, FailureThreshold: 3}
}
