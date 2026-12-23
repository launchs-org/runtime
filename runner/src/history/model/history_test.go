package model

import (
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
)

// TestHistoryQuery_Cursor は、続きの位置が往復で変わらず、壊れた cursor を断ることを確かめる。
func TestHistoryQuery_Cursor(test *testing.T) {
	at := time.Date(2026, 12, 23, 1, 2, 3, 4000, time.UTC)
	query, err := NewHistoryQuery("w-1", 5, HistoryCursor{Time: at, ID: 7}.Encode())
	if err != nil || query.After == nil || query.After.ID != 7 || !query.After.Time.Equal(at) || query.Limit != 5 || query.WorkloadID != "w-1" {
		test.Errorf("渡した位置に戻るはずが %+v、%v でした", query, err)
	}
	if first, err := NewHistoryQuery("w-1", 5, ""); err != nil || first.After != nil {
		test.Errorf("cursor が空なら最初からのはずが %+v、%v でした", first, err)
	}
	for name, cursor := range map[string]string{
		"読めない": "x", "id が数でない": rule.EncodeCursor(at, "abc"), "id が 0": rule.EncodeCursor(at, "0"),
	} {
		if _, err := NewHistoryQuery("w-1", 5, cursor); !errors.Is(err, rule.ErrInvalidCursor) {
			test.Errorf("%s は ErrInvalidCursor のはずが %v でした", name, err)
		}
	}
}

// TestHistoryPage_Next は、1件多く読めたときだけ、最後に返す行の位置が続きになることを確かめる。
func TestHistoryPage_Next(test *testing.T) {
	position := func(id int64) HistoryCursor { return HistoryCursor{Time: time.Unix(id, 0), ID: id} }
	if page := NewHistoryPage([]int64{3, 2, 1}, 2, position); len(page.Items) != 2 || page.NextCursor != position(2).Encode() {
		test.Errorf("2件で、続きは 2 の後のはずが %+v でした", page)
	}
	if page := NewHistoryPage([]int64{3, 2}, 2, position); len(page.Items) != 2 || page.NextCursor != "" {
		test.Errorf("ちょうどなら続きは無いはずが %+v でした", page)
	}
}
