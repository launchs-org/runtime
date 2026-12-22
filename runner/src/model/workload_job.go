package model

import sharedmodel "github.com/launchs-org/shared/model"

// CheckLongRunning は、long_running だけの操作ができるかを確かめる。job なら ErrNotSupportedForJob。
func (workload Workload) CheckLongRunning() error {
	if workload.record.Type == sharedmodel.WorkloadTypeJob {
		return ErrNotSupportedForJob
	}
	return nil
}

// CheckAcceptsSpecChange は、台数や版を変えてよいかを確かめる。削除中なら削除中のエラー、job なら ErrNotSupportedForJob。
func (workload Workload) CheckAcceptsSpecChange() error {
	if err := workload.CheckAcceptsChange(); err != nil {
		return err
	}
	return workload.CheckLongRunning()
}
