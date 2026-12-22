package model

import (
	"slices"
	"time"
)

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

// NextVersion は、新しい版の番号を返す(一番大きい版 + 1)。
// 巻き戻した後でも、使った番号を使い回さないため、今の版ではなく一番大きい版から決める。
func (state DeployState) NextVersion() int {
	return state.LatestVersion + 1
}

// Deploy は、公開した Spec の版に切り替える。版は spec の番号(DeployState.NextVersion)。
// ポートの有無も切り替わるので、応答の internal_address が新しい版のものになる。
// あるべき状態が変わるので、generation を 1 増やす(watcher が見直すまで progressing になる)。
func (workload *Workload) Deploy(spec Spec, now time.Time) error {
	if err := workload.CheckAcceptsSpecChange(); err != nil {
		return err
	}
	workload.switchSpec(spec.Version(), len(spec.Ports()) > 0, now)
	return nil
}

// Rollback は、指定した版に切り替える。target は、その版の Spec の行(無ければ nil)。
// 削除中なら ErrWorkloadDeleting か ErrTenantDeleting、版が無ければ ErrSpecNotFound。
// 今の版を指したときは何も変えない(PaaS が送り直しても、generation と updated_at が動かず、progressing に戻らないようにするため)。
// 新しい版は作らない。
func (workload *Workload) Rollback(version int, target *SpecRecord, now time.Time) error {
	if err := workload.CheckAcceptsSpecChange(); err != nil {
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
// 今までの版は、反映が終わるまで動いていることがあるので、外れた版として覚える。
func (workload *Workload) switchSpec(version int, hasPorts bool, now time.Time) {
	workload.advance(now)
	if previous := workload.record.SpecVersion; !slices.Contains(workload.record.SupersededVersions, previous) {
		// 元の配列を書き換えないよう、写してから足す(保存の前に、変える前の値と比べるため)
		workload.record.SupersededVersions = append(slices.Clone(workload.record.SupersededVersions), previous)
	}
	workload.record.SpecVersion = version
	workload.record.HasPorts = hasPorts
}
