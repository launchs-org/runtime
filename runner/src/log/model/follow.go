package model

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"

	"github.com/launchs-org/runner/base/rule"
)

// ErrTooManyLogFollows は、同時の追尾の数が上限に達していることを表す。
var ErrTooManyLogFollows = errors.New("同時のログの追尾が上限に達しています")

// LogPosition は、追尾の位置。(xid、id) がこれより後の行を、まだ送っていない。
//
// xid は行を書いたトランザクションの番号。時刻や id の順だと、遅れてコミットされた行が
// 送った位置より前に現れて抜けるので、トランザクションの番号の順に読む。
type LogPosition struct {
	Xid uint64
	ID  int64
}

// Encode は、Last-Event-ID に使う、中身を見せない文字列にする。
func (position LogPosition) Encode() string {
	raw := "p|" + strconv.FormatUint(position.Xid, 10) + "|" + strconv.FormatInt(position.ID, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// After は、position が other より後ろかを返す。
func (position LogPosition) After(other LogPosition) bool {
	return position.Xid > other.Xid || (position.Xid == other.Xid && position.ID > other.ID)
}

// decodeLogPosition は、Encode した文字列を元に戻す。
func decodeLogPosition(encoded string) (LogPosition, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return LogPosition{}, false
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 3 || parts[0] != "p" {
		return LogPosition{}, false
	}
	xid, xidErr := strconv.ParseUint(parts[1], 10, 64)
	id, idErr := strconv.ParseInt(parts[2], 10, 64)
	if xidErr != nil || idErr != nil || id < 0 {
		return LogPosition{}, false
	}
	return LogPosition{Xid: xid, ID: id}, true
}

// LogFollow は、検証を通った追尾の条件。
type LogFollow struct {
	Query  LogQuery     // 絞り込み(since、instance、stream)。どの Workload かは service が入れる
	Resume *LogPosition // Last-Event-ID の位置。無ければ nil
}

// NewLogFollow は、追尾の条件を検証する。lastEventID は Last-Event-ID ヘッダー(無ければ空)。
func NewLogFollow(input LogQueryInput, lastEventID string) (LogFollow, error) {
	// 追尾は新しいログを流し続けるので、終わりや件数の指定は意味を持たない。黙って無視せず断る
	var problems rule.Problems
	for _, item := range []struct {
		field string
		given bool
	}{
		{"until", input.Until != ""},
		{"cursor", input.Cursor != ""},
		{"limit", input.LimitGiven},
	} {
		if item.given {
			problems.Add(item.field, "follow と一緒には使えません")
		}
	}
	var follow LogFollow
	if lastEventID != "" {
		position, ok := decodeLogPosition(lastEventID)
		if !ok {
			problems.Add("Last-Event-ID", "受け取った id をそのまま渡してください")
		}
		follow.Resume = &position
	}
	if err := problems.Err(); err != nil {
		return LogFollow{}, err
	}
	// 残りの絞り込みの決まりは、一覧と同じ
	input.Follow, input.Limit = "", 1
	query, err := NewLogQuery(input)
	if err != nil {
		return LogFollow{}, err
	}
	follow.Query = query
	return follow, nil
}

// LogBatch は、追尾の1回の読み込みの結果。
type LogBatch struct {
	Entries []LogEntry // (xid、id) の順
	Horizon uint64     // この番号より前のトランザクションは、すべて終わっている(後から行が現れない)
	Full    bool       // 上限まで読んだので、まだ残りがあるかもしれない
	Alive   bool       // Workload の行がまだある
}

// LogSink は、追尾の送り先(controller が満たし、service が使う)。どちらも、相手に届くように送り切る。
type LogSink interface {
	// Position は、今の位置だけを送る。最初の1回で、応答を始める。
	Position(position LogPosition) error
	// Entries は、行を順に送る。
	Entries(entries []LogEntry) error
}
