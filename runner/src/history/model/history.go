// Package model は、状態の履歴と、終わった Instance の記録の値と、一覧の条件を持つ。
package model

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// 履歴の一覧の件数の範囲(runner/docs/openapi.yaml の HistoryLimit)。
const (
	DefaultHistoryLimit = 100
	MaxHistoryLimit     = 1000
)

// WorkloadEvent は、状態の履歴の1件。書くのは watcher。
type WorkloadEvent struct {
	ID                 int64
	Time               time.Time
	PreviousStatus     *string // 初めて見たときは nil
	PreviousReadyCount *int
	Status             string
	ReadyCount         int
	Count              *int // job は nil
	SpecVersion        int
	RestartGeneration  *int            // job は nil
	Reasons            json.RawMessage // 保存されている [{code, message}] のまま返す
}

// InstanceExit は、終わった Instance の記録の1件。書くのは watcher。
type InstanceExit struct {
	ID          int64
	Instance    string
	SpecVersion int
	StartedAt   *time.Time
	FinishedAt  time.Time
	ExitCode    *int
	Reason      string
}

// HistoryCursor は、履歴の一覧の続きの位置。最後に返した行の時刻と id。
type HistoryCursor struct {
	Time time.Time
	ID   int64
}

// Encode は、中身を見せない文字列にする。
func (cursor HistoryCursor) Encode() string {
	return rule.EncodeCursor(cursor.Time, strconv.FormatInt(cursor.ID, 10))
}

// HistoryQuery は、履歴の一覧の条件。いつも新しい順に読む。
type HistoryQuery struct {
	WorkloadID sharedmodel.WorkloadID
	Limit      int
	After      *HistoryCursor // 前のページの続きの位置
}

// NewHistoryQuery は、cursor を読んで条件を作る。壊れていれば ErrInvalidCursor。
func NewHistoryQuery(id sharedmodel.WorkloadID, limit int, cursor string) (HistoryQuery, error) {
	query := HistoryQuery{WorkloadID: id, Limit: limit}
	if cursor == "" {
		return query, nil
	}
	at, raw, err := rule.DecodeCursor(cursor)
	if err != nil {
		return HistoryQuery{}, err
	}
	rowID, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || rowID < 1 {
		return HistoryQuery{}, rule.ErrInvalidCursor
	}
	query.After = &HistoryCursor{Time: at, ID: rowID}
	return query, nil
}

// HistoryPage は、履歴の一覧の1ページ分。新しい順。
type HistoryPage[Item any] struct {
	Items      []Item
	NextCursor string // 次のページを取るときに渡す。最後なら空
}

// NewHistoryPage は、limit より1件多く読んだ行から、1ページを作る。多い1件があれば、続きがある。
func NewHistoryPage[Item any](items []Item, limit int, position func(Item) HistoryCursor) HistoryPage[Item] {
	if len(items) <= limit {
		return HistoryPage[Item]{Items: items}
	}
	items = items[:limit]
	return HistoryPage[Item]{Items: items, NextCursor: position(items[limit-1]).Encode()}
}
