package model

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/launchs-org/shared/model"
)

var (
	// ErrTenantNotFound は、Tenant が無い(消え終わった)ことを表す(API では 404)。
	ErrTenantNotFound = errors.New("Tenant が見つかりません")
	// ErrTenantDeleting は、削除中の Tenant を変えようとしたことを表す(API では 409 deleting)。
	ErrTenantDeleting = errors.New("Tenant は削除中です")
)

// TenantStatus は、API で返す Tenant の状態。
type TenantStatus string

const (
	// TenantCreating は、まだ使える状態になっていない(作っている途中、まだ一度も見ていない)。
	TenantCreating TenantStatus = model.TenantStatusCreating
	// TenantReady は、使える状態。watcher が確かめて書く。
	TenantReady TenantStatus = model.TenantStatusReady
	// TenantDeleting は、削除を受け付けた。
	TenantDeleting TenantStatus = "deleting"
)

// NewTenantID は、新しい Tenant の ID(UUID v7)を発行する。
// 時刻の順に並ぶ ID にして、DB の索引が偏らないようにする。
func NewTenantID() (model.TenantID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("UUID v7 の作成: %w", err)
	}
	return model.TenantID(id.String()), nil
}

// ParseTenantID は、文字列を Tenant の ID として読む。UUID でなければ ErrTenantNotFound を返す。
// 形の違う ID は、あり得ない ID なので、「その Tenant は無い」として扱う。
func ParseTenantID(raw string) (model.TenantID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return "", ErrTenantNotFound
	}
	return model.TenantID(id.String()), nil
}

// TenantRecord は、DB の1行と Tenant を行き来するための値。runner の repository が使う。
type TenantRecord struct {
	ID                model.TenantID
	Name              string
	Quota             model.Quota
	DeleteRequestedAt *time.Time
	Status            *string
	Reason            *string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// Tenant は利用者の区切り(= namespace)。
// 状態は、runner が書く削除の受け付け(deleteRequestedAt)と、watcher が書く状態(status)の2つから決まる。
type Tenant struct {
	record TenantRecord
}

// NewTenant は、受け付けた Tenant を作る。status は watcher の列なので、書かずに NULL のままにする。
// 時刻は DB の精度(マイクロ秒)にそろえる。一覧の cursor が、DB の値と食い違わないようにするため。
func NewTenant(id model.TenantID, name TenantName, quota model.Quota, now time.Time) Tenant {
	stamp := now.UTC().Truncate(time.Microsecond)
	return Tenant{record: TenantRecord{
		ID: id, Name: name.String(), Quota: quota, CreatedAt: stamp, UpdatedAt: stamp,
	}}
}

// RestoreTenant は、DB から読んだ行を Tenant に戻す。
func RestoreTenant(record TenantRecord) Tenant {
	return Tenant{record: record}
}

// Record は、DB に書くための値を返す。
func (tenant Tenant) Record() TenantRecord {
	return tenant.record
}

// ID は Tenant の ID を返す。
func (tenant Tenant) ID() model.TenantID { return tenant.record.ID }

// Name は Tenant の表示用の name を返す。
func (tenant Tenant) Name() string { return tenant.record.Name }

// Quota は Tenant の上限を返す。
func (tenant Tenant) Quota() model.Quota { return tenant.record.Quota }

// CreatedAt は作った時刻を返す。
func (tenant Tenant) CreatedAt() time.Time { return tenant.record.CreatedAt }

// Reason は状態の理由を返す。無ければ nil。
func (tenant Tenant) Reason() *string { return tenant.record.Reason }

// Status は、API で返す状態を決める(dev-docs/database.md の「状態と削除の列の分け方」)。
// 削除の受け付けがあれば、status に関係なく deleting。status が NULL なら、まだ一度も見ていないので creating。
func (tenant Tenant) Status() TenantStatus {
	if tenant.record.DeleteRequestedAt != nil {
		return TenantDeleting
	}
	if tenant.record.Status == nil {
		return TenantCreating
	}
	return TenantStatus(*tenant.record.Status)
}

// Cursor は、この Tenant を最後に返した一覧の続きの位置を返す。
func (tenant Tenant) Cursor() TenantCursor {
	return TenantCursor{CreatedAt: tenant.record.CreatedAt, ID: tenant.record.ID}
}

// TenantChange は、API で受け取った Tenant の変更。送られた項目だけが入る。
type TenantChange struct {
	Name  *string
	Quota QuotaInput
}

// Apply は変更を適用する。送られた項目だけが変わり、送られなかった項目(上限の中の項目も)は変わらない。
// 削除中なら ErrTenantDeleting。何も送られていなければ InputError。
// 検証が通ってから書き換えるので、断った場合は Tenant は変わらない。
func (tenant *Tenant) Apply(change TenantChange, now time.Time) error {
	if tenant.Status() == TenantDeleting {
		return ErrTenantDeleting
	}
	if change.Name == nil && change.Quota.IsEmpty() {
		return newInputError("body", "変える項目を1つ以上送ってください")
	}
	next := tenant.record
	if change.Name != nil {
		name, err := NewTenantName(*change.Name)
		if err != nil {
			return err
		}
		next.Name = name.String()
	}
	quota, err := change.Quota.Overlay(next.Quota)
	if err != nil {
		return err
	}
	next.Quota = quota
	next.UpdatedAt = now.UTC().Truncate(time.Microsecond)
	tenant.record = next
	return nil
}

// RequestDelete は、削除を受け付けた印を付ける。
// 削除中にもう一度呼ばれても、最初の時刻を残す(PaaS が送り直しても、削除の受け付けが変わらないようにするため)。
func (tenant *Tenant) RequestDelete(now time.Time) {
	if tenant.record.DeleteRequestedAt != nil {
		return
	}
	stamp := now.UTC().Truncate(time.Microsecond)
	tenant.record.DeleteRequestedAt = &stamp
	tenant.record.UpdatedAt = stamp
}

// CheckAcceptsWorkloads は、この Tenant が Workload の作成を受け付ける状態かを返す。
// 削除中の Tenant には作れない(ErrTenantDeleting)。service(レジストリに問い合わせる前の早めの確認)と、
// 保存のトランザクションの中の確認(AdmitWorkload)が、同じ判断を使うための唯一の場所。
func (tenant Tenant) CheckAcceptsWorkloads() error {
	if tenant.Status() == TenantDeleting {
		return ErrTenantDeleting
	}
	return nil
}

// AdmitWorkload は、この Tenant の中に Workload をもう1つ作ってよいかを決める。
// existing は、今ある Workload の数(削除中も、消え終わるまで数える。Kubernetes ではまだ動いているため)。
// 削除中の Tenant には作れず(ErrTenantDeleting)、上限に達していれば ErrQuotaExceeded。
func (tenant Tenant) AdmitWorkload(existing int) error {
	if err := tenant.CheckAcceptsWorkloads(); err != nil {
		return err
	}
	if existing >= tenant.record.Quota.Workloads {
		return ErrQuotaExceeded
	}
	return nil
}
