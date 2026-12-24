// Package table は、watcher の repository どうしで使い回す、DB の小さな部品を持つ。
package table

import "gorm.io/gorm"

// OnlyIDs は、column が ids のどれかの行だけに絞る。ids が無ければ絞らない。column はコードの中の決まった名前だけを渡すこと。
func OnlyIDs[ID ~string](column string, ids []ID) func(*gorm.DB) *gorm.DB {
	return func(tx *gorm.DB) *gorm.DB {
		if len(ids) == 0 {
			return tx
		}
		values := make([]string, 0, len(ids))
		for _, id := range ids {
			values = append(values, string(id))
		}
		return tx.Where(column+" IN ?", values)
	}
}
