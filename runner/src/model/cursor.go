package model

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// maxCursorMicros は、cursor の時刻の上限(西暦 9999 年の終わり。UNIX 時刻のマイクロ秒)。PostgreSQL の timestamptz と time.Time が
// 扱える範囲の外の時刻を、そのまま DB に渡すと、500 になるため。
const maxCursorMicros = 253402300799999999

// encodeCursor は、作った順(created_at、id)の続きの位置を、中身を見せない文字列にする。
// PaaS が中身に頼らず、そのまま返すだけにするため。Tenant と Workload の一覧が同じ形を使う。
func encodeCursor(createdAt time.Time, id string) string {
	raw := fmt.Sprintf("%d,%s", createdAt.UnixMicro(), id)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeCursor は、encodeCursor の文字列を元に戻す。壊れていたり、時刻が範囲の外(負、西暦 9999 年より後)なら ErrInvalidCursor。
// 範囲の外の時刻は、DB への問い合わせが失敗して 500 になるので、ここで 400 にする。
func decodeCursor(encoded string) (time.Time, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return time.Time{}, "", ErrInvalidCursor
	}
	micros, id, found := strings.Cut(string(raw), ",")
	if !found || id == "" {
		return time.Time{}, "", ErrInvalidCursor
	}
	value, err := strconv.ParseInt(micros, 10, 64)
	if err != nil || value < 0 || value > maxCursorMicros {
		return time.Time{}, "", ErrInvalidCursor
	}
	return time.UnixMicro(value).UTC(), id, nil
}
