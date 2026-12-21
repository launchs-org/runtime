package model

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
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

// Encode は、中身を見せない文字列にする。PaaS が中身に頼らず、そのまま返すだけにするため。
func (cursor TenantCursor) Encode() string {
	raw := fmt.Sprintf("%d,%s", cursor.CreatedAt.UnixMicro(), cursor.ID)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeTenantCursor は、Encode した文字列を元に戻す。壊れていれば ErrInvalidCursor。
func DecodeTenantCursor(encoded string) (TenantCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return TenantCursor{}, ErrInvalidCursor
	}
	micros, id, found := strings.Cut(string(raw), ",")
	if !found || id == "" {
		return TenantCursor{}, ErrInvalidCursor
	}
	value, err := strconv.ParseInt(micros, 10, 64)
	if err != nil {
		return TenantCursor{}, ErrInvalidCursor
	}
	parsedID, err := ParseTenantID(id)
	if err != nil {
		return TenantCursor{}, ErrInvalidCursor
	}
	return TenantCursor{CreatedAt: time.UnixMicro(value).UTC(), ID: parsedID}, nil
}
