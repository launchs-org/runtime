package model

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/launchs-org/runner/base/auth"
	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

const (
	// maxContentBytes は、env の value と files の content の合計の上限(1MiB)。
	// Kubernetes の ConfigMap と Secret の上限に合わせる。
	maxContentBytes = 1 << 20
	// maxCommandBytes は、command と args の合計の上限(64KiB)。
	maxCommandBytes = 64 << 10
	// maxCommandItems は、command と args を合わせた個数の上限。
	maxCommandItems = 1000
	// InitialSpecVersion は、Workload を作ったときの Spec の版。
	InitialSpecVersion = 1
	// maxImageLength は、イメージの書き方の最大の長さ。
	maxImageLength = 1024
	// DefaultStopGraceSeconds は、止めるときに待つ秒数の既定値。
	DefaultStopGraceSeconds = 30
	// defaultDeployTimeoutSeconds は、反映を待つ時間の既定値(5 分)。
	defaultDeployTimeoutSeconds = 300
	// defaultJobRetries は、job が失敗したときにやり直す回数の既定値。
	defaultJobRetries = 3
	// defaultJobTimeoutSeconds は、job の実行時間の上限の既定値(1 時間)。
	defaultJobTimeoutSeconds = 3600
)

// ErrSpecTooLarge は、env と files の中身の合計が 1MiB を超えたことを表す(API では 400 spec_too_large)。
var ErrSpecTooLarge = errors.New("env と files の合計が 1MiB を超えています")

// SpecInput は、API で受け取った Spec。省かれた項目は、nil か空。
// まだ使えない項目(image_pull_auth)は、中身を持たず、送られたかだけを持つ。
// 黙って捨てると、PaaS が効いていると思い込むので、受け取った上で断る。
type SpecInput struct {
	Image                string
	Command              []string
	Args                 []string
	Env                  []EnvInput
	Files                []FileInput
	Ports                []PortInput
	Resources            ResourcesInput
	StopGraceSeconds     *int
	DeployTimeoutSeconds *int
	Retries              *int              // job だけの項目。long_running では常に断る
	TimeoutSeconds       *int              // 同上
	HealthCheck          *HealthCheckInput // null と省略は nil。{} は、中身の無い入力(省略と同じ)
	Mounts               []MountInput
	APIPermissions       []auth.PermissionInput
	ImagePullAuthGiven   bool // 後で作る項目
}

// Spec は、何を動かすかの1つの版。作ったら変えない。
// 版とイメージの digest は、Publish で決まる(受け取った時点では、まだ無い)。
type Spec struct {
	version              int
	image                rule.ImageRef
	digest               rule.ImageDigest
	command              []string
	args                 []string
	env                  []EnvVar
	files                []File
	mounts               []Mount
	ports                []Port
	resources            Resources
	healthCheck          HealthCheck
	stopGraceSeconds     int
	deployTimeoutSeconds int  // long_running だけ。job は 0
	retries              *int // job だけ
	timeoutSeconds       *int // job だけ
	permissions          []auth.Permission
	createdAt            time.Time
}

// NewSpec は、long_running の Spec を確かめて作る。誤りはすべて集めて、項目の場所つきで InputError にする。
// 項目の場所は prefix から始める(Workload の作成なら spec。空なら項目の名前だけ)。
func NewSpec(prefix string, input SpecInput, limits rule.Limits) (Spec, error) {
	list := &problemList{}
	spec := newSpec(list, prefix, input, limits, sharedmodel.WorkloadTypeLongRunning)
	if err := list.err(); err != nil {
		return Spec{}, err
	}
	return spec, nil
}

// fieldPath は、項目の場所を作る。prefix が空なら name だけ(先頭に . が付かないようにする)。
func fieldPath(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "." + name
}

// newSpec は、Spec の各項目を確かめて、不正を list に集める。
// kind によって使える項目が違う。job でも long_running でもないときは、type の指摘だけで十分なので、long_running として確かめる。
func newSpec(list *problemList, prefix string, input SpecInput, limits rule.Limits, kind sharedmodel.WorkloadType) Spec {
	spec := Spec{
		image:     newImage(list, fieldPath(prefix, "image"), input.Image),
		command:   input.Command,
		args:      input.Args,
		env:       newEnvVars(list, fieldPath(prefix, "env"), input.Env),
		files:     newFiles(list, fieldPath(prefix, "files"), input.Files),
		resources: newResources(list, fieldPath(prefix, "resources"), input.Resources, limits),
	}
	spec.mounts = newMounts(list, fieldPath(prefix, "mounts"), input.Mounts, spec.files)
	spec.permissions = auth.NewPermissions(&list.Problems, fieldPath(prefix, "api_permissions"), input.APIPermissions)
	checkCommand(list, prefix, input)
	spec.stopGraceSeconds = pickSeconds(list, fieldPath(prefix, "stop_grace_seconds"), input.StopGraceSeconds,
		secondsRange{fallback: DefaultStopGraceSeconds, minimum: 0, maximum: maxStopGraceSeconds})
	if kind == sharedmodel.WorkloadTypeJob {
		spec.addJobFields(list, prefix, input, limits)
	} else {
		spec.addLongRunningFields(list, prefix, input, limits)
	}
	checkUnsupported(list, prefix, input)
	if spec.contentBytes() > maxContentBytes {
		list.tooLarge = true
	}
	return spec
}

// addLongRunningFields は、long_running だけの項目を確かめて入れ、job の項目が送られていたら断る。
func (spec *Spec) addLongRunningFields(list *problemList, prefix string, input SpecInput, limits rule.Limits) {
	spec.ports = newPorts(list, fieldPath(prefix, "ports"), input.Ports)
	spec.deployTimeoutSeconds = pickSeconds(list, fieldPath(prefix, "deploy_timeout_seconds"), input.DeployTimeoutSeconds,
		secondsRange{fallback: defaultDeployTimeoutSeconds, minimum: sharedmodel.MinDeployTimeoutSeconds, maximum: limits.MaxDeployTimeoutSeconds})
	spec.healthCheck = newHealthCheck(list, fieldPath(prefix, "health_check"), input.HealthCheck,
		probeContext{ports: spec.ports, timeout: spec.deployTimeoutSeconds})
	if input.Retries != nil {
		list.Add(fieldPath(prefix, "retries"), "long_running では使えません(job だけの項目です)")
	}
	if input.TimeoutSeconds != nil {
		list.Add(fieldPath(prefix, "timeout_seconds"), "long_running では使えません(job だけの項目です)")
	}
}

// newImage は、イメージの書き方の、レジストリに問い合わせる前の確認を行う。
// 書き方そのものの確認(タグと digest の形)は、レジストリを扱う registry が行う。
func newImage(list *problemList, field, raw string) rule.ImageRef {
	switch {
	case raw == "":
		list.Add(field, "必須です")
	case len(raw) > maxImageLength:
		list.Add(field, "1024 バイト以下にしてください")
	case strings.ContainsRune(raw, 0):
		list.Add(field, "NUL 文字は使えません")
	}
	return rule.ImageRef(raw)
}

// commandGroup は、コマンドの並びと、その項目の場所。
type commandGroup struct {
	field  string
	values []string
}

// checkCommand は、command と args と、ヘルスチェックの command の確認に、NUL が無いことと、個数と合計の大きさを確かめる。
// NUL は PostgreSQL の jsonb に入らず、プロセスの引数にも渡せない。ヘルスチェックのコマンドも、同じ上限に足して数える
// (別々に数えると、同じ Spec に入る量が、上限の何倍にもなるため)。
func checkCommand(list *problemList, prefix string, input SpecInput) {
	groups := append([]commandGroup{
		{fieldPath(prefix, "command"), input.Command}, {fieldPath(prefix, "args"), input.Args},
	}, input.HealthCheck.probeCommands(prefix)...)
	items, total := 0, 0
	for _, group := range groups {
		items += len(group.values)
	}
	if items > maxCommandItems {
		list.Add(fieldPath(prefix, "command"), fmt.Sprintf("command と args とヘルスチェックの command は合わせて %d 個までにしてください", maxCommandItems))
		return
	}
	for _, group := range groups {
		for index, value := range group.values {
			total += len(value)
			if strings.ContainsRune(value, 0) {
				list.Add(fmt.Sprintf("%s[%d]", group.field, index), "NUL 文字は使えません")
			}
		}
	}
	if total > maxCommandBytes {
		list.Add(fieldPath(prefix, "command"), "command と args とヘルスチェックの command は合わせて 64KiB 以下にしてください")
	}
}

// secondsRange は、秒数の既定値と、許す範囲。
type secondsRange struct {
	fallback int // 省かれたときの値
	minimum  int
	maximum  int
}

// pickSeconds は、秒数(や回数)を確かめる。省かれたら既定値を返す。
func pickSeconds(list *problemList, field string, given *int, allowed secondsRange) int {
	if given == nil {
		// 既定値が上限(環境変数で下げられる)を超えるときは、上限の値にする
		return min(allowed.fallback, allowed.maximum)
	}
	if message := rule.Range(*given, allowed.minimum, allowed.maximum); message != "" {
		list.Add(field, message)
		return min(allowed.fallback, allowed.maximum)
	}
	return *given
}

// checkUnsupported は、まだ使えない項目が送られたら断る。
func checkUnsupported(list *problemList, prefix string, input SpecInput) {
	if input.ImagePullAuthGiven {
		list.Add(fieldPath(prefix, "image_pull_auth"), "この項目はまだ使えません")
	}
}

// contentBytes は、env の value と files の content の、UTF-8 のバイト数の合計を返す(秘密の値も暗号化する前の大きさで数える)。
func (spec Spec) contentBytes() int {
	total := 0
	for _, env := range spec.env {
		total += len(env.value.Reveal())
	}
	for _, file := range spec.files {
		total += len(file.content.Reveal())
	}
	return total
}

// Publish は、版とイメージの digest を決めた Spec を返す。受け取っただけの Spec は、この後で DB に保存できる形になる。
// 時刻は DB の精度(マイクロ秒)にそろえる。
func (spec Spec) Publish(version int, digest rule.ImageDigest, now time.Time) Spec {
	spec.version = version
	spec.digest = digest
	spec.createdAt = now.UTC().Truncate(time.Microsecond)
	return spec
}

// Version は版を返す。
func (spec Spec) Version() int { return spec.version }

// Image は、送られたままのイメージ(タグのこともある)を返す。
func (spec Spec) Image() rule.ImageRef { return spec.image }

// ImageDigest は、digest に固定したイメージを返す。
func (spec Spec) ImageDigest() rule.ImageDigest { return spec.digest }

// Command は command を返す。省かれていれば nil。
func (spec Spec) Command() []string { return spec.command }

// Args は args を返す。省かれていれば nil。
func (spec Spec) Args() []string { return spec.args }

// Env は環境変数の一覧を返す。
func (spec Spec) Env() []EnvVar { return spec.env }

// Files はファイルの一覧を返す。
func (spec Spec) Files() []File { return spec.files }

// Ports はポートの一覧を返す。
func (spec Spec) Ports() []Port { return spec.ports }

// HealthCheck はヘルスチェックを返す。どちらの確認も省かれていれば、空のもの。
func (spec Spec) HealthCheck() HealthCheck { return spec.healthCheck }

// portRecords は、ポートを DB の形で返す(実際に使う readiness を決めるのに使う)。
func (spec Spec) portRecords() []sharedmodel.PortRecord {
	records := make([]sharedmodel.PortRecord, 0, len(spec.ports))
	for _, port := range spec.ports {
		records = append(records, sharedmodel.PortRecord{Name: port.name.String(), Port: port.number, Protocol: string(port.protocol)})
	}
	return records
}

// Resources は確保する資源を返す。
func (spec Spec) Resources() Resources { return spec.resources }

// StopGraceSeconds は、止めるときに待つ秒数を返す。
func (spec Spec) StopGraceSeconds() int { return spec.stopGraceSeconds }

// DeployTimeoutSeconds は、反映を待つ秒数を返す。
func (spec Spec) DeployTimeoutSeconds() int { return spec.deployTimeoutSeconds }

// CreatedAt は作った時刻を返す。
func (spec Spec) CreatedAt() time.Time { return spec.createdAt }

// APIPermissions は、この版の Workload が、実行基盤の API でできることを返す。
func (spec Spec) APIPermissions() []auth.Permission { return spec.permissions }
