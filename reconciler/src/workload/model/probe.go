package model

import (
	"errors"
	"fmt"

	sharedmodel "github.com/launchs-org/shared/model"
)

// ErrProbePortMissing は、確認が指すポートが、同じ Spec に無い(または TCP でない)ことを表す。
// runner が保存の前に確かめているので、DB が壊れているときだけ起きる。黙って確認を外さず、その Workload の反映だけを失敗にする。
var ErrProbePortMissing = errors.New("確認が指すポートが Spec にありません")

// Probe は、反映する1つの確認(readiness か liveness)。Kubernetes の probe になる。
// ポートは、Spec の name ではなく番号で持つ(Kubernetes の probe には番号を渡す)。
type Probe struct {
	Type                string // http、tcp、command
	Port                int    // http と tcp のとき
	Path                string // http のとき
	Command             []string
	InitialDelaySeconds int
	PeriodSeconds       int
	TimeoutSeconds      int
	FailureThreshold    int
}

// restoreProbes は、DB の行から、実際に使う readiness と liveness を決める。
// readiness を省いたときの確認は shared/model が決め(runner が比べるときと同じ)、ポートが無ければ readiness も無い。
func restoreProbes(record *SpecRecord, ports []Port) (readiness, liveness *Probe, err error) {
	if readiness, err = restoreProbe(sharedmodel.EffectiveReadiness(record.HealthCheck, record.Ports), ports); err != nil {
		return nil, nil, fmt.Errorf("readiness: %w", err)
	}
	if record.HealthCheck != nil {
		if liveness, err = restoreProbe(record.HealthCheck.Liveness, ports); err != nil {
			return nil, nil, fmt.Errorf("liveness: %w", err)
		}
	}
	return readiness, liveness, nil
}

// restoreProbe は、DB の1つの確認を、反映する確認にする。無ければ nil。
func restoreProbe(record *sharedmodel.ProbeRecord, ports []Port) (*Probe, error) {
	if record == nil {
		return nil, nil
	}
	probe := &Probe{
		Type: record.Type, Path: record.Path, Command: record.Command, InitialDelaySeconds: record.InitialDelaySeconds,
		PeriodSeconds: record.PeriodSeconds, TimeoutSeconds: record.TimeoutSeconds, FailureThreshold: record.FailureThreshold,
	}
	if record.Type == sharedmodel.ProbeTypeCommand {
		return probe, nil
	}
	for _, port := range ports {
		if port.Name == record.Port && port.Protocol.Transport() == "tcp" {
			probe.Port = port.Number
			return probe, nil
		}
	}
	return nil, fmt.Errorf("ポート %s: %w", record.Port, ErrProbePortMissing)
}
