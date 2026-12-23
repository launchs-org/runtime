package repository

import "gorm.io/gorm"

// onlyIDs は、column が ids のどれかの行だけに絞る。ids が無ければ絞らない。column はコードの中の決まった名前だけを渡すこと。
func onlyIDs[ID ~string](column string, ids []ID) func(*gorm.DB) *gorm.DB {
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
