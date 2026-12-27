package cluster

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
)

// TestPodObservation_Message は、kubelet やランタイムが入れた文を、コンテナが書いたものとして扱わないことを確かめる。
func TestPodObservation_Message(test *testing.T) {
	for reason, want := range map[string]string{"Completed": "text", "Error": "text", "OOMKilled": "text", "StartError": "", "ContainerStatusUnknown": ""} {
		got := containerMessage(&corev1.ContainerStateTerminated{Reason: reason, Message: "text"})
		if got != want {
			test.Errorf("%s: %q のはずが %q でした", reason, want, got)
		}
	}
}
