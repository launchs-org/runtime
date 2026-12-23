// Package table は、どの機能の repository も使う、DB の読み書きの小さな部品を持つ。特定の機能のことは知らない。
package table

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// MissingAs は、行が無いときのエラー(gorm.ErrRecordNotFound)を missing に変え、他のエラーは action を付けて包む。
func MissingAs(err, missing error, action string) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return missing
	}
	return fmt.Errorf("%s: %w", action, err)
}

// UTCPointer は、時刻の指す先を UTC にそろえる。
func UTCPointer(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	utc := value.UTC()
	return &utc
}

// MountInUseSQL は、Workload(w)が mount(m)の Volume を使っているとみなす条件。
//
// 今の版のほかに、反映が終わるまで(settled_generation が generation と違う間)は、最後に反映が終わった後で
// 今の版から外れた版(superseded_versions)も見る。その Instance が、まだ書いていることがあるため。
// 反映が終わる前の、もっと古い版は見ない(とっくに手放した Volume を、再起動のたびに使用中に戻さないため)。
const MountInUseSQL = `m.workload_id = w.id AND (m.version = w.spec_version
	OR (w.settled_generation IS DISTINCT FROM w.generation AND w.superseded_versions @> to_jsonb(m.version)))`
