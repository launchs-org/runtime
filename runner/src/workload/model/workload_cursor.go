package model

import (
	"encoding/base64"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// WorkloadCursor は、Workload の一覧の続きの位置。Tenant の中を作った順(created_at、id)に並べ、最後に返した行を指す。
type WorkloadCursor struct {
	CreatedAt time.Time
	ID        sharedmodel.WorkloadID
}

// Encode は、中身を見せない文字列にする。
func (cursor WorkloadCursor) Encode() string {
	return rule.EncodeCursor(cursor.CreatedAt, cursor.ID.String())
}

// DecodeWorkloadCursor は、Encode した文字列を元に戻す。壊れていれば ErrInvalidCursor。
func DecodeWorkloadCursor(encoded string) (WorkloadCursor, error) {
	createdAt, id, err := rule.DecodeCursor(encoded)
	if err != nil {
		return WorkloadCursor{}, err
	}
	parsedID, err := rule.ParseWorkloadID(id)
	if err != nil {
		return WorkloadCursor{}, rule.ErrInvalidCursor
	}
	return WorkloadCursor{CreatedAt: createdAt, ID: parsedID}, nil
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
		return SpecCursor{}, rule.ErrInvalidCursor
	}
	version, err := strconv.Atoi(strings.TrimPrefix(string(raw), "v"))
	// DB の版は int32 なので、超える値は DB への問い合わせが失敗して 500 になる。ここで 400 にする
	if err != nil || version < 1 || version > math.MaxInt32 {
		return SpecCursor{}, rule.ErrInvalidCursor
	}
	return SpecCursor{Version: version}, nil
}

// SpecPage は、Spec の一覧の1ページ分。
type SpecPage struct {
	Items      []Spec
	NextCursor string // 次のページを取るときに渡す。最後なら空
}
