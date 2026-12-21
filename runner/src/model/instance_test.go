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
		pod  PodObservation
		want InstanceState
	}{
		{"準備ができて動いていれば running", PodObservation{Phase: "Running", ContainerRunning: true, Ready: true}, InstanceRunning},
		{"動いていても準備できていなければ starting", PodObservation{Phase: "Running", ContainerRunning: true}, InstanceStarting},
		{"Pending は starting", PodObservation{Phase: "Pending", WaitingReason: "ContainerCreating"}, InstanceStarting},
		{"消えている途中は terminated", PodObservation{Phase: "Running", ContainerRunning: true, Ready: true, Deleting: true}, InstanceTerminated},
		{"Succeeded は terminated", PodObservation{Phase: "Succeeded"}, InstanceTerminated},
		{"Failed は failed", PodObservation{Phase: "Failed"}, InstanceFailed},
		{"CrashLoopBackOff は failed", PodObservation{Phase: "Running", WaitingReason: "CrashLoopBackOff"}, InstanceFailed},
		{"ImagePullBackOff は failed", PodObservation{Phase: "Pending", WaitingReason: "ImagePullBackOff"}, InstanceFailed},
		{"ErrImagePull は failed", PodObservation{Phase: "Pending", WaitingReason: "ErrImagePull"}, InstanceFailed},
		{"InvalidImageName は failed", PodObservation{Phase: "Pending", WaitingReason: "InvalidImageName"}, InstanceFailed},
		{"CreateContainerConfigError は failed", PodObservation{Phase: "Pending", WaitingReason: "CreateContainerConfigError"}, InstanceFailed},
		{"CreateContainerError は failed", PodObservation{Phase: "Pending", WaitingReason: "CreateContainerError"}, InstanceFailed},
		{"RunContainerError は failed", PodObservation{Phase: "Pending", WaitingReason: "RunContainerError"}, InstanceFailed},
		{"消えている途中は、失敗の理由があっても terminated", PodObservation{Phase: "Running", WaitingReason: "CrashLoopBackOff", Deleting: true}, InstanceTerminated},
		{"知らない待ちの理由は starting", PodObservation{Phase: "Pending", WaitingReason: "PodInitializing"}, InstanceStarting},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := NewInstance(testCase.pod).State; got != testCase.want {
				test.Errorf("%s のはずが %s でした", testCase.want, got)
			}
		})
	}
}

// TestNewInstance_LastError は、last_error が待ちの理由と前回の終了から作られ、自由文を含まないことを確かめる。
func TestNewInstance_LastError(test *testing.T) {
	started := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		pod  PodObservation
		want string // 空なら nil
	}{
		{"何も無ければ nil", PodObservation{Phase: "Running"}, ""},
		{"待ちの理由だけ", PodObservation{WaitingReason: "ImagePullBackOff"}, "ImagePullBackOff"},
		{"前回の終了だけ", PodObservation{LastTermination: &Termination{Reason: "OOMKilled", ExitCode: 137}}, "前回: OOMKilled(終了コード 137)"},
		{"両方", PodObservation{WaitingReason: "CrashLoopBackOff", LastTermination: &Termination{Reason: "Error", ExitCode: 1}}, "CrashLoopBackOff、前回: Error(終了コード 1)"},
		{"理由が空でも終了コードは出す", PodObservation{LastTermination: &Termination{ExitCode: 2}}, "前回: 終了(終了コード 2)"},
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
	instance := NewInstance(PodObservation{Name: "api-1", SpecVersion: 3, Restarts: 4, StartedAt: &started})
	if instance.ID != "api-1" || instance.SpecVersion != 3 || instance.Restarts != 4 || instance.StartedAt == nil || strings.Contains(instance.ID, " ") {
		test.Errorf("基本の項目が写っていません: %+v", instance)
	}
}
