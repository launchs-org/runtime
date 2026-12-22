package model

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	sharedmodel "github.com/launchs-org/shared/model"
)

var (
	// ErrWorkloadNotFound は、Workload が無い(消え終わった)ことを表す(API では 404)。
	ErrWorkloadNotFound = errors.New("Workload が見つかりません")
	// ErrWorkloadDeleting は、削除中の Workload を変えようとしたことを表す(API では 409 deleting)。
	ErrWorkloadDeleting = errors.New("Workload は削除中です")
	// ErrQuotaExceeded は、Tenant の Workload の数の上限を超えることを表す(API では 409 quota_exceeded)。
	ErrQuotaExceeded = errors.New("Tenant の Workload の数が上限に達しています")
	// ErrNotSupportedForJob は、job にできない操作(台数の変更、デプロイ、再起動、巻き戻し)をしようとしたことを表す(API では 409 not_supported_for_job)。
	ErrNotSupportedForJob = errors.New("job にはできない操作です")
	// ErrSpecNotFound は、Spec の版が無いことを表す(API では 404)。
	ErrSpecNotFound = errors.New("Spec の版が見つかりません")
)

// WorkloadStatus は、API で返す Workload の状態。
type WorkloadStatus string

const (
	// WorkloadProgressing は、台数がそろうのを待っている(まだ一度も見ていない状態も含む)。
	WorkloadProgressing WorkloadStatus = sharedmodel.WorkloadStatusProgressing
	// WorkloadRunning は、全台が今の版で使える状態。
	WorkloadRunning WorkloadStatus = sharedmodel.WorkloadStatusRunning
	// WorkloadDegraded は、失敗している。
	WorkloadDegraded WorkloadStatus = sharedmodel.WorkloadStatusDegraded
	// WorkloadStopped は、count が 0 で止まっている。
	WorkloadStopped WorkloadStatus = sharedmodel.WorkloadStatusStopped
	// WorkloadSucceeded は、job が成功して終わった。
	WorkloadSucceeded WorkloadStatus = sharedmodel.WorkloadStatusSucceeded
	// WorkloadFailed は、job が失敗して終わった。
	WorkloadFailed WorkloadStatus = sharedmodel.WorkloadStatusFailed
	// WorkloadDeleting は、削除を受け付けた(Tenant が削除中のときも含む)。
	WorkloadDeleting WorkloadStatus = "deleting"
)

// NewWorkloadID は、新しい Workload の ID(UUID v7)を発行する。
// 時刻の順に並ぶ ID にして、DB の索引が偏らないようにする。
func NewWorkloadID() (sharedmodel.WorkloadID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("UUID v7 の作成: %w", err)
	}
	return sharedmodel.WorkloadID(id.String()), nil
}

// ParseWorkloadID は、文字列を Workload の ID として読む。UUID でなければ ErrWorkloadNotFound を返す。
// 形の違う ID は、あり得ない ID なので、「その Workload は無い」として扱う。
func ParseWorkloadID(raw string) (sharedmodel.WorkloadID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return "", ErrWorkloadNotFound
	}
	return sharedmodel.WorkloadID(id.String()), nil
}

// Reason は、状態の理由(Workload の reasons の1項目)。watcher が書く。
type Reason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WorkloadRecord は、DB の1行と Workload を行き来するための値。runner の repository が使う。
// watcher が書く列(Status 以降)は、読むだけで、runner は書かない。
type WorkloadRecord struct {
	ID                sharedmodel.WorkloadID
	TenantID          sharedmodel.TenantID
	Name              string
	Type              sharedmodel.WorkloadType
	Count             *int
	SpecVersion       int
	RestartGeneration *int
	// Generation は、あるべき状態(台数、段階 3 からは版と再起動)を変えるたびに 1 増える。1 から始まる。runner が書く。
	Generation        int64
	DeleteRequestedAt *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time

	Status              *string
	Reasons             []Reason
	ObservedSpecVersion *int
	ReadyCount          *int
	// ObservedGeneration は、watcher が Status を判断したときに見た Generation。Status と一緒に書かれる。
	ObservedGeneration *int64
	ExitCode           *int
	FinishedAt         *time.Time

	// 次の2つは、他の表から読んで補う値(Workload の行にある列ではない)
	TenantDeleting bool // Tenant が削除中か
	HasPorts       bool // 今の版の Spec にポートがあるか(internal_address を組み立てるのに使う)
}

// Workload は、動かすものの本体。
// 状態は、runner が書く削除の受け付け(deleteRequestedAt)と、watcher が書く状態(status)から決まる。
type Workload struct {
	record WorkloadRecord
}

// NewWorkload は、受け付けた Workload を作る。status などの watcher の列は、NULL のままにする。
// 時刻は DB の精度(マイクロ秒)にそろえる。一覧の cursor が、DB の値と食い違わないようにするため。
func NewWorkload(id sharedmodel.WorkloadID, tenantID sharedmodel.TenantID, request WorkloadRequest, now time.Time) Workload {
	stamp := now.UTC().Truncate(time.Microsecond)
	record := WorkloadRecord{
		ID: id, TenantID: tenantID, Name: request.Name().String(), Type: request.Type(),
		SpecVersion: InitialSpecVersion, Generation: 1,
		CreatedAt: stamp, UpdatedAt: stamp,
		Reasons: []Reason{}, HasPorts: len(request.Spec().Ports()) > 0,
	}
	// job は台数も再起動も持たない(DB の制約でも NULL)
	if request.Type() == sharedmodel.WorkloadTypeLongRunning {
		count, restarts := request.Count().Int(), 0
		record.Count, record.RestartGeneration = &count, &restarts
	}
	return Workload{record: record}
}

// RestoreWorkload は、DB から読んだ行を Workload に戻す。
func RestoreWorkload(record WorkloadRecord) Workload {
	return Workload{record: record}
}

// Record は、DB に書くための値を返す。
func (workload Workload) Record() WorkloadRecord { return workload.record }

// ID は Workload の ID を返す。
func (workload Workload) ID() sharedmodel.WorkloadID { return workload.record.ID }

// TenantID は、属する Tenant の ID を返す。
func (workload Workload) TenantID() sharedmodel.TenantID { return workload.record.TenantID }

// Name は Workload の name を返す。
func (workload Workload) Name() string { return workload.record.Name }

// Type は Workload の種類を返す。
func (workload Workload) Type() sharedmodel.WorkloadType { return workload.record.Type }

// Count は台数を返す。job は nil。
func (workload Workload) Count() *int { return workload.record.Count }

// SpecVersion は、今動かすべき Spec の版を返す。
func (workload Workload) SpecVersion() int { return workload.record.SpecVersion }

// ObservedSpecVersion は、全台への反映が終わった版を返す。まだ一度も終わっていなければ nil。
func (workload Workload) ObservedSpecVersion() *int { return workload.record.ObservedSpecVersion }

// RestartGeneration は、再起動を指示した回数を返す。job は nil。
func (workload Workload) RestartGeneration() *int { return workload.record.RestartGeneration }

// Reasons は、状態の理由の一覧を返す。無ければ空。
// 変えた後を watcher がまだ見ていない間は、古い理由を返さず、空にする(状態が progressing になるのと同じ理由)。
func (workload Workload) Reasons() []Reason {
	if workload.record.Reasons == nil || workload.awaitingObservation() {
		return []Reason{}
	}
	return workload.record.Reasons
}

// ReadyCount は、動いている数を返す。まだ一度も見ていなければ 0。
func (workload Workload) ReadyCount() int {
	if workload.record.ReadyCount == nil {
		return 0
	}
	return *workload.record.ReadyCount
}

// ExitCode は、job の終了コードを返す。終わるまで nil。
func (workload Workload) ExitCode() *int { return workload.record.ExitCode }

// FinishedAt は、job が終わった時刻を返す。終わるまで nil。
func (workload Workload) FinishedAt() *time.Time { return workload.record.FinishedAt }

// CreatedAt は作った時刻を返す。
func (workload Workload) CreatedAt() time.Time { return workload.record.CreatedAt }

// awaitingObservation は、watcher が status を書いた後で、あるべき状態が変わり、まだ見直していないかを返す。
// observed_generation が NULL(status があるのに無い)のときも、見直していないものとして扱う(安全な側に倒す)。
func (workload Workload) awaitingObservation() bool {
	if workload.record.Status == nil {
		return false
	}
	observed := workload.record.ObservedGeneration
	return observed == nil || *observed != workload.record.Generation
}

// Status は、API で返す状態を決める(dev-docs/database.md の「状態と削除の列の分け方」)。
// 削除の受け付けか、Tenant の削除があれば、status に関係なく deleting。
// 次に、status があっても、あるべき状態を変えた後を watcher がまだ見ていなければ progressing
// (変えた直後に古い running を返すと、PaaS が反映の前に成功とみなすため)。
// status が NULL なら、まだ一度も見ていないので最初の状態。
// count が 0 の stopped は、作ったとき(generation が 1)のままの場合だけ。count 2 で作って、見られる前に 0 に変えたものは、
// Pod がまだ動いているので stopped とは言えず、progressing(watcher が Pod の消えたのを見て stopped にする)。
func (workload Workload) Status() WorkloadStatus {
	if workload.record.DeleteRequestedAt != nil || workload.record.TenantDeleting {
		return WorkloadDeleting
	}
	if workload.awaitingObservation() {
		return WorkloadProgressing
	}
	if workload.record.Status != nil {
		return WorkloadStatus(*workload.record.Status)
	}
	if workload.record.Count != nil && *workload.record.Count == 0 && workload.record.Generation == 1 {
		return WorkloadStopped
	}
	// job は作ったら実行するので、まだ見ていなくても running
	if workload.record.Type == sharedmodel.WorkloadTypeJob {
		return WorkloadRunning
	}
	return WorkloadProgressing
}

// InternalAddress は、クラスタ内のアドレス(<name>.<namespace>.svc.cluster.local)を返す。ポートが無ければ nil。
// ポートが無い Workload には Service を作らないので、届くアドレスが無い。保存せず、毎回組み立てる。
func (workload Workload) InternalAddress() *string {
	if !workload.record.HasPorts {
		return nil
	}
	address := workload.record.Name + "." + workload.record.TenantID.Namespace() + ".svc.cluster.local"
	return &address
}

// Cursor は、この Workload を最後に返した一覧の続きの位置を返す。
func (workload Workload) Cursor() WorkloadCursor {
	return WorkloadCursor{CreatedAt: workload.record.CreatedAt, ID: workload.record.ID}
}

// CheckAcceptsChange は、変えてよい状態かを確かめる。削除中の Workload(ErrWorkloadDeleting)と、
// 削除中の Tenant の中の Workload(ErrTenantDeleting)は変えられない。
// 台数、デプロイ、巻き戻しが、保存の中で使う。レジストリに問い合わせる前に断るために、service も使う。
func (workload Workload) CheckAcceptsChange() error {
	if workload.record.DeleteRequestedAt != nil {
		return ErrWorkloadDeleting
	}
	if workload.record.TenantDeleting {
		return ErrTenantDeleting
	}
	return nil
}

// Scale は台数を変える。削除中なら ErrWorkloadDeleting か ErrTenantDeleting。
// 台数を変えても Spec は作らず、observed_spec_version も変わらない(watcher が台数がそろったかを見て決める)。
// 同じ台数への変更は何も変わらないので、generation も updated_at も変えない
// (PaaS が送り直すたびに progressing に戻って、成功の判断が遅れないようにするため)。
func (workload *Workload) Scale(count Count, now time.Time) error {
	if err := workload.CheckAcceptsSpecChange(); err != nil {
		return err
	}
	value := count.Int()
	if workload.record.Count != nil && *workload.record.Count == value {
		return nil
	}
	workload.record.Count = &value
	workload.record.Generation++
	workload.record.UpdatedAt = now.UTC().Truncate(time.Microsecond)
	return nil
}

// Restart は、中身を変えずに入れ替える(再起動)ことを受け付ける。再起動を指示した回数と generation を 1 増やす。
// count が 0 でも増やす(0 から増やしたときに、今の回数で起動するため)。削除中なら ErrWorkloadDeleting か ErrTenantDeleting、
// job なら ErrNotSupportedForJob。再起動のたびに必ず入れ替えるので、同じ要求の送り直しも、その分だけ入れ替わる(PaaS が決めること)。
func (workload *Workload) Restart(now time.Time) error {
	if err := workload.CheckAcceptsSpecChange(); err != nil {
		return err
	}
	next := *workload.record.RestartGeneration + 1
	workload.record.RestartGeneration = &next
	workload.record.Generation++
	workload.record.UpdatedAt = now.UTC().Truncate(time.Microsecond)
	return nil
}

// RequestDelete は、削除を受け付けた印を付ける。
// 削除中にもう一度呼ばれても、最初の時刻を残す(PaaS が送り直しても、削除の受け付けが変わらないようにするため)。
// Tenant が削除中でも受け付ける(中身は Tenant と一緒に消えるので、重ねて消す要求も成功にする)。
func (workload *Workload) RequestDelete(now time.Time) {
	if workload.record.DeleteRequestedAt != nil {
		return
	}
	stamp := now.UTC().Truncate(time.Microsecond)
	workload.record.DeleteRequestedAt = &stamp
	workload.record.UpdatedAt = stamp
}
