package model

import "time"

// DeployState は、デプロイの判断に要る、ロックした後の今の状態。repository が、ロックを取ってから読んで渡す。
type DeployState struct {
	Workload Workload
	// Current は、今の版(Workload の spec_version)の Spec の行。秘密の値は暗号文のまま。
	Current SpecRecord
	// LatestVersion は、その Workload の一番大きい版。新しい版の番号は、これ + 1(巻き戻した後でも、番号を使い回さない)。
	LatestVersion int
}

// DeployChange は、デプロイで書く内容。新しい版の Spec の行と、版を切り替えた後の Workload。
type DeployChange struct {
	Workload Workload
	Spec     SpecRecord
}

// CheckAcceptsChange は、変えてよい状態かを確かめる。削除中の Workload と、削除中の Tenant の中の Workload は変えられない
// (ErrWorkloadDeleting、ErrTenantDeleting)。レジストリに問い合わせる前に断るために、service が使う。
func (workload Workload) CheckAcceptsChange() error {
	return workload.checkChangeable()
}

// Deploy は、新しい版に切り替える。版は、呼ぶ側が決めた番号(一番大きい版 + 1)。
// ポートの有無も切り替わるので、応答の internal_address が新しい版のものになる。
// あるべき状態が変わるので、generation を 1 増やす(watcher が見直すまで progressing になる)。
func (workload *Workload) Deploy(version int, hasPorts bool, now time.Time) error {
	if err := workload.checkChangeable(); err != nil {
		return err
	}
	workload.switchSpec(version, hasPorts, now)
	return nil
}

// Rollback は、指定した版に切り替える。target は、その版の Spec の行(無ければ nil)。
// 削除中なら ErrWorkloadDeleting か ErrTenantDeleting、版が無ければ ErrSpecNotFound。
// 今の版を指したときは何も変えない(PaaS が送り直しても、generation と updated_at が動かず、progressing に戻らないようにするため)。
// 新しい版は作らない。
func (workload *Workload) Rollback(version int, target *SpecRecord, now time.Time) error {
	if err := workload.checkChangeable(); err != nil {
		return err
	}
	if target == nil {
		return ErrSpecNotFound
	}
	if workload.record.SpecVersion == version {
		return nil
	}
	workload.switchSpec(version, len(target.Ports) > 0, now)
	return nil
}

// switchSpec は、動かす版を切り替える。generation を増やして、updated_at を進める。
func (workload *Workload) switchSpec(version int, hasPorts bool, now time.Time) {
	workload.record.SpecVersion = version
	workload.record.HasPorts = hasPorts
	workload.record.Generation++
	workload.record.UpdatedAt = now.UTC().Truncate(time.Microsecond)
}
