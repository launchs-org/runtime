package model

import sharedmodel "github.com/launchs-org/shared/model"

// CheckLongRunning は、long_running だけの操作ができるかを確かめる。job なら ErrNotSupportedForJob。
func (workload Workload) CheckLongRunning() error {
	if workload.record.Type == sharedmodel.WorkloadTypeJob {
		return ErrNotSupportedForJob
	}
	return nil
}

// CheckDeletable は、単独で削除してよいかを確かめる。パイプラインの step は ErrPipelineStep(パイプラインごと消す)。
// すでに削除中の step と、削除中の Tenant の中の step は、消える途中なので、重ねた削除も受け付ける。
func (workload Workload) CheckDeletable() error {
	if workload.record.PipelineID != nil && workload.record.DeleteRequestedAt == nil && !workload.record.TenantDeleting {
		return ErrPipelineStep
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
