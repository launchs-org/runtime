package model

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

const (
	// maxProbePathBytes は、http の確認のパスの上限。
	maxProbePathBytes = 2048
	// maxProbeSeconds は、確認の猶予、間隔、待ちの上限(1 時間)。
	maxProbeSeconds = 3600
	// maxFailureThreshold は、続けて失敗してよい回数の上限。
	maxFailureThreshold = 1000
	// readinessMargin は、readiness の猶予に足す秒数。10 秒続けて準備できてから成功とみなす(minReadySeconds)ので、
	// 猶予がこれと合わせて deploy_timeout_seconds 以上だと、必ず時間切れになる。
	readinessMargin = 10
)

// 確認の項目の既定値(Kubernetes の既定値と同じ。dev-docs/concepts.md の「ヘルスチェック」)。
const (
	defaultProbePeriodSeconds    = 10
	defaultProbeTimeoutSeconds   = 1
	defaultProbeFailureThreshold = 3
)

// ProbeInput は、API で受け取った1つの確認。省かれた項目は、nil か空。
type ProbeInput struct {
	Type                string
	Port                string
	Path                string
	Command             []string
	InitialDelaySeconds *int
	PeriodSeconds       *int
	TimeoutSeconds      *int
	FailureThreshold    *int
}

// HealthCheckInput は、API で受け取ったヘルスチェック。nil の確認は省かれたもの。
type HealthCheckInput struct {
	Readiness *ProbeInput
	Liveness  *ProbeInput
}

// Probe は、検証を通った1つの確認。既定値を入れた形で持つ。
type Probe struct {
	record sharedmodel.ProbeRecord
}

// Type は確認の種類(http、tcp、command)を返す。
func (probe Probe) Type() string { return probe.record.Type }

// Port は、確認するポートの name を返す。command なら空。
func (probe Probe) Port() string { return probe.record.Port }

// Path は、http の確認のパスを返す。
func (probe Probe) Path() string { return probe.record.Path }

// Command は、command の確認のコマンドを返す。
func (probe Probe) Command() []string { return probe.record.Command }

// InitialDelaySeconds は、確かめ始めるまでの猶予の秒数を返す。
func (probe Probe) InitialDelaySeconds() int { return probe.record.InitialDelaySeconds }

// PeriodSeconds は、確かめる間隔の秒数を返す。
func (probe Probe) PeriodSeconds() int { return probe.record.PeriodSeconds }

// TimeoutSeconds は、1回の確認を待つ秒数を返す。
func (probe Probe) TimeoutSeconds() int { return probe.record.TimeoutSeconds }

// FailureThreshold は、続けて何回失敗したら失敗とみなすかを返す。
func (probe Probe) FailureThreshold() int { return probe.record.FailureThreshold }

// HealthCheck は、Spec のヘルスチェック。nil の確認は省かれたもの(readiness は、実際に使う確認が別に決まる)。
type HealthCheck struct {
	readiness *Probe
	liveness  *Probe
}

// Readiness は、省かれていれば nil を返す(応答でも省いたままにする)。
func (health HealthCheck) Readiness() *Probe { return health.readiness }

// Liveness は、省かれていれば nil を返す。
func (health HealthCheck) Liveness() *Probe { return health.liveness }

// IsEmpty は、どちらの確認も省かれているかを返す。
func (health HealthCheck) IsEmpty() bool { return health.readiness == nil && health.liveness == nil }

// Record は、DB に書くための値を返す。どちらも省かれていれば nil(DB では NULL)。
func (health HealthCheck) Record() *sharedmodel.HealthCheckRecord {
	if health.IsEmpty() {
		return nil
	}
	record := &sharedmodel.HealthCheckRecord{}
	if health.readiness != nil {
		probe := health.readiness.record
		record.Readiness = &probe
	}
	if health.liveness != nil {
		probe := health.liveness.record
		record.Liveness = &probe
	}
	return record
}

// restoreHealthCheck は、DB から読んだ値を HealthCheck に戻す。
func restoreHealthCheck(record *sharedmodel.HealthCheckRecord) HealthCheck {
	if record == nil {
		return HealthCheck{}
	}
	var health HealthCheck
	if record.Readiness != nil {
		health.readiness = &Probe{record: *record.Readiness}
	}
	if record.Liveness != nil {
		health.liveness = &Probe{record: *record.Liveness}
	}
	return health
}

// probeContext は、確認の検証に要る、同じ Spec の他の項目。
type probeContext struct {
	ports []Port
	// timeout は deploy_timeout_seconds。readiness の猶予が長すぎないかを確かめる
	timeout int
}

// newHealthCheck は、ヘルスチェックを確かめて作る。null と {} は、省略と同じ。
// 確認の port は、同じ Spec の http か tcp のポートの name でなければならない(udp は TCP で確かめられない)。
func newHealthCheck(list *problemList, prefix string, input *HealthCheckInput, siblings probeContext) HealthCheck {
	if input == nil {
		return HealthCheck{}
	}
	var health HealthCheck
	if input.Readiness != nil {
		health.readiness = newProbe(list, fieldPath(prefix, "readiness"), *input.Readiness, siblings)
		if health.readiness != nil && health.readiness.record.InitialDelaySeconds+readinessMargin >= siblings.timeout {
			list.Add(fieldPath(prefix, "readiness.initial_delay_seconds"),
				fmt.Sprintf("deploy_timeout_seconds(%d)から %d 秒を引いた値より小さくしてください(準備できてから %d 秒続くのを待つので、これ以上だと必ず時間切れになります)",
					siblings.timeout, readinessMargin, readinessMargin))
		}
	}
	if input.Liveness != nil {
		health.liveness = newProbe(list, fieldPath(prefix, "liveness"), *input.Liveness, siblings)
	}
	return health
}

// newProbe は、1つの確認を確かめて作る。不正があれば list に足して nil を返す。
func newProbe(list *problemList, prefix string, input ProbeInput, siblings probeContext) *Probe {
	before := list.Len()
	record := sharedmodel.ProbeRecord{
		Type: input.Type, Port: input.Port, Path: input.Path, Command: input.Command,
		InitialDelaySeconds: pickProbeNumber(list, fieldPath(prefix, "initial_delay_seconds"), input.InitialDelaySeconds, secondsRange{fallback: 0, minimum: 0, maximum: maxProbeSeconds}),
		PeriodSeconds:       pickProbeNumber(list, fieldPath(prefix, "period_seconds"), input.PeriodSeconds, secondsRange{fallback: defaultProbePeriodSeconds, minimum: 1, maximum: maxProbeSeconds}),
		TimeoutSeconds:      pickProbeNumber(list, fieldPath(prefix, "timeout_seconds"), input.TimeoutSeconds, secondsRange{fallback: defaultProbeTimeoutSeconds, minimum: 1, maximum: maxProbeSeconds}),
		FailureThreshold:    pickProbeNumber(list, fieldPath(prefix, "failure_threshold"), input.FailureThreshold, secondsRange{fallback: defaultProbeFailureThreshold, minimum: 1, maximum: maxFailureThreshold}),
	}
	switch input.Type {
	case sharedmodel.ProbeTypeHTTP:
		checkProbePort(list, prefix, input, siblings.ports)
		checkProbePath(list, prefix, input.Path)
		rejectProbeField(list, prefix, "command", len(input.Command) > 0, input.Type)
	case sharedmodel.ProbeTypeTCP:
		checkProbePort(list, prefix, input, siblings.ports)
		rejectProbeField(list, prefix, "path", input.Path != "", input.Type)
		rejectProbeField(list, prefix, "command", len(input.Command) > 0, input.Type)
	case sharedmodel.ProbeTypeCommand:
		if len(input.Command) == 0 {
			list.Add(fieldPath(prefix, "command"), "command の確認では必須です")
		}
		rejectProbeField(list, prefix, "port", input.Port != "", input.Type)
		rejectProbeField(list, prefix, "path", input.Path != "", input.Type)
	default:
		list.Add(fieldPath(prefix, "type"), "http、tcp、command のどれかにしてください")
	}
	if list.Len() > before {
		return nil
	}
	return &Probe{record: record}
}

// rejectProbeField は、その種類で使わない項目が送られていたら断る(効いていないのに、効いていると思い込まれないため)。
func rejectProbeField(list *problemList, prefix, field string, given bool, kind string) {
	if given {
		list.Add(fieldPath(prefix, field), kind+" の確認では使えません")
	}
}

// pickProbeNumber は、確認の数の項目を確かめる。省かれたら既定値を返す(範囲は秒数と同じ形で持つ)。
func pickProbeNumber(list *problemList, field string, given *int, allowed secondsRange) int {
	if given == nil {
		return allowed.fallback
	}
	if message := rule.Range(*given, allowed.minimum, allowed.maximum); message != "" {
		list.Add(field, message)
		return allowed.fallback
	}
	return *given
}

// checkProbePort は、http と tcp の確認の port が、同じ Spec の http か tcp のポートの name かを確かめる。
func checkProbePort(list *problemList, prefix string, input ProbeInput, ports []Port) {
	field := fieldPath(prefix, "port")
	if input.Port == "" {
		list.Add(field, input.Type+" の確認では必須です")
		return
	}
	for _, port := range ports {
		if port.name.String() != input.Port {
			continue
		}
		if port.protocol.Transport() != "tcp" {
			list.Add(field, "udp のポートは TCP で確かめられません(http か tcp のポートを指してください)")
		}
		return
	}
	list.Add(field, "この Spec の ports にその name のポートがありません")
}

// checkProbePath は、http の確認のパスを確かめる。
func checkProbePath(list *problemList, prefix, path string) {
	field := fieldPath(prefix, "path")
	switch {
	case path == "":
		list.Add(field, "http の確認では必須です")
	case !strings.HasPrefix(path, "/"):
		list.Add(field, "/ で始めてください")
	case strings.HasPrefix(path, "//"):
		// kubelet は URL として読むので、// の次をホストとみなして捨て、別のパスを確かめてしまう
		list.Add(field, "// では始められません")
	case len(path) > maxProbePathBytes:
		list.Add(field, fmt.Sprintf("%d バイト以下にしてください", maxProbePathBytes))
	case strings.IndexFunc(path, unsafePathRune) >= 0:
		list.Add(field, "制御文字、空白、# は使えません")
	}
}

// unsafePathRune は、確認のパスに使えない文字(制御文字、空白、#)かを返す。
// kubelet が組み立てる URL が壊れたり、# 以降が落ちて別のパスを確かめたりしないようにするため。
func unsafePathRune(char rune) bool {
	return char < 0x20 || char == 0x7f || unicode.IsSpace(char) || char == '#'
}

// probeCommands は、ヘルスチェックの command の確認のコマンドを、項目の場所つきで返す(command と args に足して数えるため)。
func (input *HealthCheckInput) probeCommands(prefix string) []commandGroup {
	if input == nil {
		return nil
	}
	var groups []commandGroup
	for _, item := range []struct {
		name  string
		probe *ProbeInput
	}{{"readiness", input.Readiness}, {"liveness", input.Liveness}} {
		if item.probe != nil && len(item.probe.Command) > 0 {
			groups = append(groups, commandGroup{field: fieldPath(prefix, "health_check."+item.name+".command"), values: item.probe.Command})
		}
	}
	return groups
}

// sameProbe は、2つの確認が、実際に同じ確認かを返す。nil どうしは同じ(確かめない)。
// port は name で比べる。ポートの一覧(name と番号)を同じと確かめた後に使うので、name が同じなら番号も同じ。
func sameProbe(left, right *sharedmodel.ProbeRecord) bool {
	if left == nil || right == nil {
		return left == right
	}
	return left.Type == right.Type && left.Port == right.Port && left.Path == right.Path && slices.Equal(left.Command, right.Command) &&
		left.InitialDelaySeconds == right.InitialDelaySeconds && left.PeriodSeconds == right.PeriodSeconds &&
		left.TimeoutSeconds == right.TimeoutSeconds && left.FailureThreshold == right.FailureThreshold
}

// sameHealthCheck は、実際に使う確認どうしが同じかを返す。
// readiness を省いた Spec と、省いたときの確認を明示した Spec は同じ中身(同じ確認になる)。liveness は、省けば確かめない。
func sameHealthCheck(left, right Spec) bool {
	leftRecord, rightRecord := left.healthCheck.Record(), right.healthCheck.Record()
	if !sameProbe(sharedmodel.EffectiveReadiness(leftRecord, left.portRecords()), sharedmodel.EffectiveReadiness(rightRecord, right.portRecords())) {
		return false
	}
	return sameProbe(liveness(leftRecord), liveness(rightRecord))
}

// liveness は、DB の値から liveness を取り出す。
func liveness(record *sharedmodel.HealthCheckRecord) *sharedmodel.ProbeRecord {
	if record == nil {
		return nil
	}
	return record.Liveness
}
