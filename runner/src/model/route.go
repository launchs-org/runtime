package model

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

var (
	// ErrRouteNotFound は、Route が無い(消え終わった)ことを表す(API では 404)。
	ErrRouteNotFound = errors.New("Route が見つかりません")
	// ErrRouteDeleting は、削除中の Route を変えようとしたことを表す(API では 409 deleting)。
	ErrRouteDeleting = errors.New("Route は削除中です")
	// ErrHostTaken は、host を他の Tenant が使っていることを表す(API では 409 host_taken)。
	ErrHostTaken = errors.New("host は他の Tenant が使っています")
	// ErrRouteConflict は、同じ host と path の Route があることを表す(API では 409 route_conflict)。
	ErrRouteConflict = errors.New("同じ host と path の Route があります")
	// ErrRouteTargetIsJob は、job に向けようとしたことを表す(API では 409 route_target_not_long_running)。
	ErrRouteTargetIsJob = errors.New("Route は job に向けられません")
	// ErrRouteTargetsWorkload は、Route が向いている Workload を消そうとしたことを表す(API では 409 route_targets_workload)。
	ErrRouteTargetsWorkload = errors.New("Route が向いている Workload は削除できません")
	// ErrPortUsedByRoute は、Route が使っているポートを無くそうとしたことを表す(API では 409 port_used_by_route)。
	ErrPortUsedByRoute = errors.New("Route が使っているポートは無くせません")
)

// RouteStatus は、API で返す Route の状態。
type RouteStatus string

// RouteStatus の値。
const (
	RouteCreating RouteStatus = "creating"
	RouteReady    RouteStatus = "ready"
	RouteDeleting RouteStatus = "deleting"
)

// NewRouteID は、新しい Route の ID(UUID v7)を発行する。
func NewRouteID() (sharedmodel.RouteID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("UUID v7 の作成: %w", err)
	}
	return sharedmodel.RouteID(id.String()), nil
}

// ParseRouteID は、文字列を Route の ID として読む。UUID でなければ、あり得ない ID なので ErrRouteNotFound。
func ParseRouteID(raw string) (sharedmodel.RouteID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return "", ErrRouteNotFound
	}
	return sharedmodel.RouteID(id.String()), nil
}

// RouteInput は、API で受け取った Route の作成の要求。
type RouteInput struct {
	Host       string
	Path       string
	WorkloadID string
	Port       string
}

// RouteChange は、API で受け取った付け替えの要求。nil の項目は変えない。
type RouteChange struct {
	WorkloadID *string
	Port       *string
}

// RouteRecord は、DB の1行と Route を行き来するための値。watcher が書く列は、読むだけ。
type RouteRecord struct {
	ID                sharedmodel.RouteID
	TenantID          sharedmodel.TenantID
	Host              string
	Path              string
	WorkloadID        sharedmodel.WorkloadID
	Port              string
	Generation        int64 // 向け先を変えるたびに 1 増える。1 から始まる
	DeleteRequestedAt *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time

	Status             *string
	Reason             *string
	ObservedGeneration *int64 // Status を判断したときに見た Generation

	TenantDeleting bool // Tenant が削除中か(Tenant の表から補う値)
}

// Route は、クラスタの外からの HTTP の入口。host と path を、Workload のポートに向ける。
type Route struct {
	record RouteRecord
}

// NewRoute は、作成の要求を確かめて、Route を作る。誤りはまとめて返す。
// 向け先が受けられるかは、他の行を見ないと決まらないので、RouteTarget.Accept で別に確かめる。
func NewRoute(id sharedmodel.RouteID, tenantID sharedmodel.TenantID, input RouteInput, now time.Time) (Route, error) {
	list := &problemList{}
	host, path := newRouteHost(list, input.Host), newRoutePath(list, input.Path)
	workloadID := routeWorkloadID(list, input.WorkloadID)
	if message := rule.Name(input.Port); message != "" {
		list.Add("port", message)
	}
	if err := list.err(); err != nil {
		return Route{}, err
	}
	stamp := now.UTC().Truncate(time.Microsecond)
	return Route{record: RouteRecord{
		ID: id, TenantID: tenantID, Host: host, Path: path, WorkloadID: workloadID, Port: input.Port, Generation: 1, CreatedAt: stamp, UpdatedAt: stamp,
	}}, nil
}

// routeWorkloadID は、本文の workload_id を読む。UUID でなければ、書き間違いなので、理由を list に足す。
func routeWorkloadID(list *problemList, raw string) sharedmodel.WorkloadID {
	id, err := ParseWorkloadID(raw)
	if err != nil {
		list.Add("workload_id", "Workload の ID(UUID)にしてください")
	}
	return id
}

// RestoreRoute は、DB から読んだ行を Route に戻す。
func RestoreRoute(record RouteRecord) Route {
	return Route{record: record}
}

// Record は、DB に書くための値を返す。
func (route Route) Record() RouteRecord { return route.record }

// Status は、API で返す状態を決める。削除の受け付けか Tenant の削除があれば deleting。
// 付け替えた後を watcher がまだ見ていなければ creating(古い向け先のまま ready と返すと、PaaS が反映の前に成功とみなすため)。
func (route Route) Status() RouteStatus {
	record := route.record
	switch {
	case record.DeleteRequestedAt != nil || record.TenantDeleting:
		return RouteDeleting
	case record.Status == nil || record.ObservedGeneration == nil || *record.ObservedGeneration != record.Generation:
		return RouteCreating
	default:
		return RouteStatus(*record.Status)
	}
}

// Reason は、状態の理由を返す。無ければ nil。
func (route Route) Reason() *string { return route.record.Reason }

// Cursor は、この Route を最後に返した一覧の続きの位置を返す。
func (route Route) Cursor() RouteCursor {
	return RouteCursor{CreatedAt: route.record.CreatedAt, ID: route.record.ID}
}

// Retarget は、向け先を付け替える。何も変わらなければ、世代も時刻も動かさない。
// 削除中なら ErrRouteDeleting か ErrTenantDeleting。
func (route *Route) Retarget(change RouteChange, now time.Time) error {
	list := &problemList{}
	if change.WorkloadID == nil && change.Port == nil {
		list.Add("", "workload_id と port のどちらかを指定してください")
	}
	next := route.record
	if change.WorkloadID != nil {
		next.WorkloadID = routeWorkloadID(list, *change.WorkloadID)
	}
	if change.Port != nil {
		if message := rule.Name(*change.Port); message != "" {
			list.Add("port", message)
		}
		next.Port = *change.Port
	}
	if err := list.err(); err != nil {
		return err
	}
	if route.record.DeleteRequestedAt != nil {
		return ErrRouteDeleting
	}
	if route.record.TenantDeleting {
		return rule.ErrTenantDeleting
	}
	if next.WorkloadID == route.record.WorkloadID && next.Port == route.record.Port {
		return nil
	}
	next.Generation++
	next.UpdatedAt = now.UTC().Truncate(time.Microsecond)
	route.record = next
	return nil
}

// RequestDelete は、削除を受け付けた印を付ける。削除中にもう一度呼ばれても、最初の時刻を残す。
func (route *Route) RequestDelete(now time.Time) {
	if route.record.DeleteRequestedAt != nil {
		return
	}
	stamp := now.UTC().Truncate(time.Microsecond)
	route.record.DeleteRequestedAt = &stamp
	route.record.UpdatedAt = stamp
}
