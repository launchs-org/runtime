package cluster

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/launchs-org/reconciler/workload/model"
)

// probeManifest は、確認(readiness か liveness)を Kubernetes の probe にする。確認が無ければ nil。
//
// Kubernetes が既定値を埋める項目(successThreshold、scheme)も、こちらで明示する。
// 書いておかないと、置き換えた後に読み直した Deployment と、あるべき姿が毎回違って見え、置き換え続けてしまうため。
// command の確認の `$` は、command と args と同じく `$$` にする(kubelet が `$(NAME)` を環境変数に置き換えるため)。
func probeManifest(probe *model.Probe) *corev1.Probe {
	if probe == nil {
		return nil
	}
	built := &corev1.Probe{
		InitialDelaySeconds: int32(probe.InitialDelaySeconds), PeriodSeconds: int32(probe.PeriodSeconds),
		TimeoutSeconds: int32(probe.TimeoutSeconds), FailureThreshold: int32(probe.FailureThreshold), SuccessThreshold: 1,
	}
	switch probe.Type {
	case "http":
		built.HTTPGet = &corev1.HTTPGetAction{Path: probe.Path, Port: intstr.FromInt32(int32(probe.Port)), Scheme: corev1.URISchemeHTTP}
	case "tcp":
		built.TCPSocket = &corev1.TCPSocketAction{Port: intstr.FromInt32(int32(probe.Port))}
	default:
		built.Exec = &corev1.ExecAction{Command: escapeDollars(probe.Command)}
	}
	return built
}

// probesDiffer は、今の probe が、あるべき probe と違うかを返す。
// DeepDerivative は、あるべき姿が空や 0 の項目を見ないので、確認が手で足されたり外されたり、猶予が 0 のはずが手で変えられたりしても、
// 気づけない。そのため、確認があるかと、数の項目と、確かめ方を、こちらで比べる。
func probesDiffer(have, want *corev1.Probe) bool {
	if have == nil || want == nil {
		return have != want
	}
	if have.InitialDelaySeconds != want.InitialDelaySeconds || have.PeriodSeconds != want.PeriodSeconds ||
		have.TimeoutSeconds != want.TimeoutSeconds || have.FailureThreshold != want.FailureThreshold || have.SuccessThreshold != want.SuccessThreshold {
		return true
	}
	return handlersDiffer(have, want)
}

// handlersDiffer は、確かめ方(http、tcp、command のどれか、その中身)が違うかを返す。
func handlersDiffer(have, want *corev1.Probe) bool {
	if (have.HTTPGet == nil) != (want.HTTPGet == nil) || (have.TCPSocket == nil) != (want.TCPSocket == nil) || (have.Exec == nil) != (want.Exec == nil) || have.GRPC != nil {
		return true
	}
	switch {
	case want.HTTPGet != nil:
		return have.HTTPGet.Path != want.HTTPGet.Path || have.HTTPGet.Port != want.HTTPGet.Port || have.HTTPGet.Scheme != want.HTTPGet.Scheme
	case want.TCPSocket != nil:
		return have.TCPSocket.Port != want.TCPSocket.Port
	default:
		return !sameStrings(have.Exec.Command, want.Exec.Command)
	}
}

// sameStrings は、2つの文字列の並びが順番まで同じかを返す。
func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
