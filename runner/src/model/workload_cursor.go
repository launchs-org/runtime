package model

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"

	sharedmodel "github.com/launchs-org/shared/model"
)

// WorkloadCursor は、Workload の一覧の続きの位置。Tenant の中を作った順(created_at、id)に並べ、最後に返した行を指す。
type WorkloadCursor struct {
	CreatedAt time.Time
	ID        sharedmodel.WorkloadID
}

// Encode は、中身を見せない文字列にする。PaaS が中身に頼らず、そのまま返すだけにするため。
func (cursor WorkloadCursor) Encode() string {
	raw := fmt.Sprintf("%d,%s", cursor.CreatedAt.UnixMicro(), cursor.ID)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeWorkloadCursor は、Encode した文字列を元に戻す。壊れていれば ErrInvalidCursor。
func DecodeWorkloadCursor(encoded string) (WorkloadCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return WorkloadCursor{}, ErrInvalidCursor
	}
	micros, id, found := strings.Cut(string(raw), ",")
	if !found || id == "" {
		return WorkloadCursor{}, ErrInvalidCursor
	}
	value, err := strconv.ParseInt(micros, 10, 64)
	if err != nil {
		return WorkloadCursor{}, ErrInvalidCursor
	}
	parsedID, err := ParseWorkloadID(id)
	if err != nil {
		return WorkloadCursor{}, ErrInvalidCursor
	}
	return WorkloadCursor{CreatedAt: time.UnixMicro(value).UTC(), ID: parsedID}, nil
}

// WorkloadPage は、Workload の一覧の1ページ分。
type WorkloadPage struct {
	Items      []Workload
	NextCursor string // 次のページを取るときに渡す。最後なら空
}

// SpecCursor は、Spec の一覧の続きの位置。版の新しい順に並べ、最後に返した版を指す。
type SpecCursor struct {
	Version int
}

// Encode は、中身を見せない文字列にする。
func (cursor SpecCursor) Encode() string {
	return base64.RawURLEncoding.EncodeToString([]byte("v" + strconv.Itoa(cursor.Version)))
}

// DecodeSpecCursor は、Encode した文字列を元に戻す。壊れていれば ErrInvalidCursor。
func DecodeSpecCursor(encoded string) (SpecCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || !strings.HasPrefix(string(raw), "v") {
		return SpecCursor{}, ErrInvalidCursor
	}
	version, err := strconv.Atoi(strings.TrimPrefix(string(raw), "v"))
	if err != nil || version < 1 {
		return SpecCursor{}, ErrInvalidCursor
	}
	return SpecCursor{Version: version}, nil
}

// SpecPage は、Spec の一覧の1ページ分。
type SpecPage struct {
	Items      []Spec
	NextCursor string // 次のページを取るときに渡す。最後なら空
}
