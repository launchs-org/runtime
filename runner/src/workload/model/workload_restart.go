package model

import "time"

// advance は、あるべき状態を変えたので、世代を 1 増やし、時刻を進める。SpecVersion を書き換える前に呼ぶ。
// 前の世代の反映が終わっていれば、動いているのは今の版だけなので、外れた版の記録を空にする。
func (workload *Workload) advance(now time.Time) {
	if settled := workload.record.SettledGeneration; settled != nil && *settled == workload.record.Generation {
		workload.record.SupersededVersions = nil
	}
	workload.record.Generation++
	workload.record.UpdatedAt = now.UTC().Truncate(time.Microsecond)
}

// Restart は、中身を変えずに入れ替える(再起動)ことを受け付ける。再起動を指示した回数と generation を 1 増やす。
// count が 0 でも増やす(0 から増やしたときに、今の回数で起動するため)。削除中なら ErrWorkloadDeleting か ErrTenantDeleting、
// job なら ErrNotSupportedForJob。再起動のたびに必ず入れ替えるので、同じ要求の送り直しも、その分だけ入れ替わる(PaaS が決めること)。
func (workload *Workload) Restart(now time.Time) error {
	if err := workload.CheckAcceptsSpecChange(); err != nil {
		return err
	}
	next := *workload.record.RestartGeneration + 1
	workload.record.RestartGeneration = &next
	workload.advance(now)
	return nil
}
