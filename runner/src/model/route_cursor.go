package model

import (
	"time"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// RouteCursor は、Route の一覧の続きの位置。Tenant の中を作った順に並べ、最後に返した行を指す。
type RouteCursor struct {
	CreatedAt time.Time
	ID        sharedmodel.RouteID
}

// Encode は、中身を見せない文字列にする。
func (cursor RouteCursor) Encode() string {
	return rule.EncodeCursor(cursor.CreatedAt, cursor.ID.String())
}

// DecodeRouteCursor は、Encode した文字列を元に戻す。壊れていれば ErrInvalidCursor。
func DecodeRouteCursor(encoded string) (RouteCursor, error) {
	createdAt, id, err := rule.DecodeCursor(encoded)
	if err != nil {
		return RouteCursor{}, err
	}
	parsedID, err := ParseRouteID(id)
	if err != nil {
		return RouteCursor{}, rule.ErrInvalidCursor
	}
	return RouteCursor{CreatedAt: createdAt, ID: parsedID}, nil
}

// RoutePage は、Route の一覧の1ページ分。
type RoutePage struct {
	Items      []Route
	NextCursor string // 次のページを取るときに渡す。最後なら空
}

// RouteQuery は、Route の一覧の条件。
type RouteQuery struct {
	TenantID   sharedmodel.TenantID
	WorkloadID sharedmodel.WorkloadID // 空なら、向け先で絞らない
	After      *RouteCursor
	Limit      int
}
