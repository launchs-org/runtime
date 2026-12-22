package repository

import "time"

// logsTable は、ログを書くテーブルの名前。
const logsTable = "logs"

// logRow は、logs テーブルに書く1行。logger が書く列だけを持つ。
// id(identity)と xid(トランザクションの番号)は、DB が決めるので持たない。
type logRow struct {
	Time        time.Time `gorm:"column:time"`
	TenantID    string    `gorm:"column:tenant_id"`
	WorkloadID  string    `gorm:"column:workload_id"`
	Instance    string    `gorm:"column:instance"`
	SpecVersion int       `gorm:"column:spec_version"`
	Stream      string    `gorm:"column:stream"`
	Message     string    `gorm:"column:message"`
}

// TableName は、行が属するテーブルの名前を返す。
func (logRow) TableName() string {
	return logsTable
}
