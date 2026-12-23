package model

import (
	"time"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// VolumeCursor は、Volume の一覧の続きの位置。Tenant の中を作った順に並べ、最後に返した行を指す。
type VolumeCursor struct {
	CreatedAt time.Time
	ID        sharedmodel.VolumeID
}

// Encode は、中身を見せない文字列にする。
func (cursor VolumeCursor) Encode() string {
	return rule.EncodeCursor(cursor.CreatedAt, cursor.ID.String())
}

// DecodeVolumeCursor は、Encode した文字列を元に戻す。壊れていれば ErrInvalidCursor。
func DecodeVolumeCursor(encoded string) (VolumeCursor, error) {
	createdAt, id, err := rule.DecodeCursor(encoded)
	if err != nil {
		return VolumeCursor{}, err
	}
	parsedID, err := ParseVolumeID(id)
	if err != nil {
		return VolumeCursor{}, rule.ErrInvalidCursor
	}
	return VolumeCursor{CreatedAt: createdAt, ID: parsedID}, nil
}

// VolumePage は、Volume の一覧の1ページ分。
type VolumePage struct {
	Items      []Volume
	NextCursor string // 次のページを取るときに渡す。最後なら空
}
