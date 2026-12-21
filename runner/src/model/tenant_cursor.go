package model

import (
	"errors"
	"time"

	"github.com/launchs-org/shared/model"
)

// ErrInvalidCursor は、一覧の cursor が読めないことを表す(API では 400)。
var ErrInvalidCursor = errors.New("cursor が正しくありません")

// TenantCursor は、Tenant の一覧の続きの位置。作った順(created_at、id)の、最後に返した行を指す。
type TenantCursor struct {
	CreatedAt time.Time
	ID        model.TenantID
}

// Encode は、中身を見せない文字列にする。
func (cursor TenantCursor) Encode() string {
	return encodeCursor(cursor.CreatedAt, cursor.ID.String())
}

// DecodeTenantCursor は、Encode した文字列を元に戻す。壊れていれば ErrInvalidCursor。
func DecodeTenantCursor(encoded string) (TenantCursor, error) {
	createdAt, id, err := decodeCursor(encoded)
	if err != nil {
		return TenantCursor{}, err
	}
	parsedID, err := ParseTenantID(id)
	if err != nil {
		return TenantCursor{}, ErrInvalidCursor
	}
	return TenantCursor{CreatedAt: createdAt, ID: parsedID}, nil
}
