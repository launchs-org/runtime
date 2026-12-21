package model

import (
	"strings"
	"testing"
	"time"
)

// TestNewInstance_State は、Pod の事実から Instance の state を決める規則を確かめる。
func TestNewInstance_State(test *testing.T) {
	cases := []struct {
		name string
		pod  InstanceObservation
		want InstanceState
	}{
		{"準備ができて動いていれば running", InstanceObservation{Phase: PhaseRunning, ContainerRunning: true, Ready: true}, InstanceRunning},
		{"動いていても準備できていなければ starting", InstanceObservation{Phase: PhaseRunning, ContainerRunning: true}, InstanceStarting},
		{"Pending は starting", InstanceObservation{Phase: PhasePending, WaitingReason: "ContainerCreating"}, InstanceStarting},
		{"消えている途中は terminated", InstanceObservation{Phase: PhaseRunning, ContainerRunning: true, Ready: true, Deleting: true}, InstanceTerminated},
		{"Succeeded は terminated", InstanceObservation{Phase: PhaseSucceeded}, InstanceTerminated},
		{"Failed は failed", InstanceObservation{Phase: PhaseFailed}, InstanceFailed},
		{"CrashLoopBackOff は failed", InstanceObservation{Phase: PhaseRunning, WaitingReason: "CrashLoopBackOff"}, InstanceFailed},
		{"ImagePullBackOff は failed", InstanceObservation{Phase: PhasePending, WaitingReason: "ImagePullBackOff"}, InstanceFailed},
		{"ErrImagePull は failed", InstanceObservation{Phase: PhasePending, WaitingReason: "ErrImagePull"}, InstanceFailed},
		{"InvalidImageName は failed", InstanceObservation{Phase: PhasePending, WaitingReason: "InvalidImageName"}, InstanceFailed},
		{"CreateContainerConfigError は failed", InstanceObservation{Phase: PhasePending, WaitingReason: "CreateContainerConfigError"}, InstanceFailed},
		{"CreateContainerError は failed", InstanceObservation{Phase: PhasePending, WaitingReason: "CreateContainerError"}, InstanceFailed},
		{"RunContainerError は failed", InstanceObservation{Phase: PhasePending, WaitingReason: "RunContainerError"}, InstanceFailed},
		{"消えている途中は、失敗の理由があっても terminated", InstanceObservation{Phase: PhaseRunning, WaitingReason: "CrashLoopBackOff", Deleting: true}, InstanceTerminated},
		{"知らない待ちの理由は starting", InstanceObservation{Phase: PhasePending, WaitingReason: "PodInitializing"}, InstanceStarting},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := NewInstance(testCase.pod).State; got != testCase.want {
				test.Errorf("%s のはずが %s でした", testCase.want, got)
			}
		})
	}
}

// TestNewInstance_LastError は、last_error が、失敗とみなす待ちの理由と、一番新しい終了から作られ、
// 正常な待ち(ContainerCreating など)と自由文を含まないことを確かめる。
func TestNewInstance_LastError(test *testing.T) {
	started := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		pod  InstanceObservation
		want string // 空なら nil
	}{
		{"何も無ければ nil", InstanceObservation{Phase: PhaseRunning}, ""},
		{"失敗とみなす待ちの理由だけ", InstanceObservation{WaitingReason: "ImagePullBackOff"}, "ImagePullBackOff"},
		{"正常な待ち(ContainerCreating)は入れない", InstanceObservation{WaitingReason: "ContainerCreating"}, ""},
		{"正常な待ち(PodInitializing)は入れない", InstanceObservation{WaitingReason: "PodInitializing"}, ""},
		{"終了だけ", InstanceObservation{Termination: &Termination{Reason: "OOMKilled", ExitCode: 137}}, "直近の終了: OOMKilled(終了コード 137)"},
		{"両方", InstanceObservation{WaitingReason: "CrashLoopBackOff", Termination: &Termination{Reason: "Error", ExitCode: 1}}, "CrashLoopBackOff、直近の終了: Error(終了コード 1)"},
		{"正常な待ちと終了なら、終了だけ", InstanceObservation{WaitingReason: "ContainerCreating", Termination: &Termination{Reason: "Error", ExitCode: 1}}, "直近の終了: Error(終了コード 1)"},
		{"理由が空でも終了コードは出す", InstanceObservation{Termination: &Termination{ExitCode: 2}}, "直近の終了: 終了(終了コード 2)"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			instance := NewInstance(testCase.pod)
			if testCase.want == "" {
				if instance.LastError != nil {
					test.Errorf("nil のはずが %q でした", *instance.LastError)
				}
				return
			}
			if instance.LastError == nil || *instance.LastError != testCase.want {
				test.Errorf("%q のはずが %v でした", testCase.want, instance.LastError)
			}
		})
	}
	instance := NewInstance(InstanceObservation{Name: "api-1", SpecVersion: 3, Restarts: 4, StartedAt: &started})
	if instance.ID != "api-1" || instance.SpecVersion != 3 || instance.Restarts != 4 || instance.StartedAt == nil || strings.Contains(instance.ID, " ") {
		test.Errorf("基本の項目が写っていません: %+v", instance)
	}
}
