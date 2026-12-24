package cluster

import (
	"strconv"
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// workloadWithProbes は、確認だけを差し替えた、テストの Workload。
func workloadWithProbes(readiness, liveness *model.Probe) model.Workload {
	workload := testWorkload()
	workload.Spec.Readiness, workload.Spec.Liveness = readiness, liveness
	return workload
}

// TestProbe_Manifest は、確認の種類ごとの probe(http、tcp、command)と、省いたときの形を確かめる。
func TestProbe_Manifest(test *testing.T) {
	base := model.Probe{PeriodSeconds: 7, TimeoutSeconds: 2, FailureThreshold: 4, InitialDelaySeconds: 5}
	test.Run("確認が無ければ probe を付けない", func(test *testing.T) {
		container := deploymentManifest(workloadWithProbes(nil, nil), "", 1, "c").Spec.Template.Spec.Containers[0]
		if container.ReadinessProbe != nil || container.LivenessProbe != nil || probeManifest(nil) != nil {
			test.Errorf("probe は付かないはずが %+v、%+v でした", container.ReadinessProbe, container.LivenessProbe)
		}
	})
	test.Run("http: GET のパスと番号、scheme、successThreshold を明示する", func(test *testing.T) {
		probe := base
		probe.Type, probe.Port, probe.Path = "http", 8080, "/health"
		got := probeManifest(&probe)
		if got.HTTPGet == nil || got.HTTPGet.Path != "/health" || got.HTTPGet.Port != intstr.FromInt32(8080) || got.HTTPGet.Scheme != corev1.URISchemeHTTP ||
			got.SuccessThreshold != 1 || got.InitialDelaySeconds != 5 || got.PeriodSeconds != 7 || got.TimeoutSeconds != 2 || got.FailureThreshold != 4 {
			test.Errorf("http の probe のはずが %+v でした", got)
		}
	})
}

// TestProbe_ManifestTCP は、tcp の確認が、ポートの番号だけの probe になることを確かめる。
func TestProbe_ManifestTCP(test *testing.T) {
	base := model.Probe{PeriodSeconds: 7, TimeoutSeconds: 2, FailureThreshold: 4, InitialDelaySeconds: 5}
	test.Run("tcp: ポートの番号", func(test *testing.T) {
		probe := base
		probe.Type, probe.Port = "tcp", 3306
		if got := probeManifest(&probe); got.TCPSocket == nil || got.TCPSocket.Port != intstr.FromInt32(3306) || got.HTTPGet != nil || got.Exec != nil {
			test.Errorf("tcp の probe のはずが %+v でした", got)
		}
	})
}

// TestProbe_ManifestCommand は、command の確認で、$ が $$ になることを確かめる。
func TestProbe_ManifestCommand(test *testing.T) {
	base := model.Probe{PeriodSeconds: 7, TimeoutSeconds: 2, FailureThreshold: 4, InitialDelaySeconds: 5}
	test.Run("command: $ は $$ になる(kubelet が $(NAME) を展開するため)", func(test *testing.T) {
		probe := base
		probe.Type, probe.Command = "command", []string{"sh", "-c", "echo $(HOME) $X"}
		got := probeManifest(&probe)
		if got.Exec == nil || got.Exec.Command[2] != "echo $$(HOME) $$X" || probe.Command[2] != "echo $(HOME) $X" {
			test.Errorf("$$ になり、元は変わらないはずが %+v、%q でした", got.Exec, probe.Command[2])
		}
	})
}

// TestWorkloadManifest_RestartAnnotation は、再起動を指示した回数が Pod のひな形の注釈になり、変わるとハッシュも変わることを確かめる。
func TestWorkloadManifest_RestartAnnotation(test *testing.T) {
	workload := testWorkload()
	manifest := deploymentManifest(workload, "", 1, "c")
	if got := manifest.Spec.Template.Annotations[sharedmodel.AnnotationRestartGeneration]; got != "3" {
		test.Errorf("注釈が 3 のはずが %q でした", got)
	}
	before, err := contentHash(workload, "", "c")
	if err != nil {
		test.Fatal(err)
	}
	workload.RestartGeneration++
	after, err := contentHash(workload, "", "c")
	if err != nil || before == after {
		test.Errorf("回数が変わればハッシュも変わるはずが %v でした", err)
	}
}

// TestClient_ApplyWorkloadRestart は、再起動の回数が変わると Deployment が置き換わり、ひな形の注釈が新しい値になることを確かめる。
// 同じ回数のままなら書かない。
func TestClient_ApplyWorkloadRestart(test *testing.T) {
	client, clientset := appliedWorkload(test)
	restarted := testWorkload()
	restarted.RestartGeneration = 4
	if err := client.ApplyWorkload(test.Context(), restarted, testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	if got := getDeployment(test, clientset, "web").Spec.Template.Annotations[sharedmodel.AnnotationRestartGeneration]; got != strconv.Itoa(4) {
		test.Errorf("注釈が 4 になるはずが %q でした", got)
	}
	changeStatus(test, clientset, "web", 2)
	clientset.ClearActions()
	if err := client.ApplyWorkload(test.Context(), restarted, testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	if got := writes(clientset); got != "" {
		test.Errorf("同じ回数なら何も書かないはずが %s でした", got)
	}
}

// TestClient_ApplyWorkloadRestoresProbes は、確認が手で足された、外された、変えられたときに、元に戻すことを確かめる。
func TestClient_ApplyWorkloadRestoresProbes(test *testing.T) {
	cases := []struct {
		name   string
		mutate func(container *corev1.Container)
		check  func(container *corev1.Container) bool
	}{
		{"readiness を外す", func(container *corev1.Container) { container.ReadinessProbe = nil },
			func(container *corev1.Container) bool {
				return container.ReadinessProbe != nil && container.ReadinessProbe.HTTPGet.Path == "/ready"
			}},
		{"liveness を外す", func(container *corev1.Container) { container.LivenessProbe = nil },
			func(container *corev1.Container) bool { return container.LivenessProbe != nil }},
		{"猶予を 0 に変える(あるべき値は 2)", func(container *corev1.Container) { container.ReadinessProbe.InitialDelaySeconds = 0 },
			func(container *corev1.Container) bool { return container.ReadinessProbe.InitialDelaySeconds == 2 }},
		{"パスを変える", func(container *corev1.Container) { container.ReadinessProbe.HTTPGet.Path = "/evil" },
			func(container *corev1.Container) bool { return container.ReadinessProbe.HTTPGet.Path == "/ready" }},
		{"コマンドを変える", func(container *corev1.Container) { container.LivenessProbe.Exec.Command = []string{"true"} },
			func(container *corev1.Container) bool { return len(container.LivenessProbe.Exec.Command) == 3 }},
		{"startupProbe を足す", func(container *corev1.Container) {
			container.StartupProbe = &corev1.Probe{ProbeHandler: corev1.ProbeHandler{Exec: &corev1.ExecAction{Command: []string{"true"}}}}
		}, func(container *corev1.Container) bool { return container.StartupProbe == nil }},
	}
	for _, testCase := range cases {
		test.Run(testCase.name+"と、戻される", func(test *testing.T) {
			client, clientset := appliedWorkload(test)
			tamperDeployment(test, clientset, func(deployment *appsv1.Deployment) { testCase.mutate(&deployment.Spec.Template.Spec.Containers[0]) })
			if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
				test.Fatal(err)
			}
			if !testCase.check(&getDeployment(test, clientset, "web").Spec.Template.Spec.Containers[0]) {
				test.Error("元に戻るはずです")
			}
		})
	}
	test.Run("確認が無い Workload に、確認が足されたら外す", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		bare := workloadWithProbes(nil, nil)
		if err := client.ApplyWorkload(test.Context(), bare, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		changeStatus(test, clientset, "web", 2)
		tamperDeployment(test, clientset, func(deployment *appsv1.Deployment) {
			deployment.Spec.Template.Spec.Containers[0].LivenessProbe = &corev1.Probe{ProbeHandler: corev1.ProbeHandler{Exec: &corev1.ExecAction{Command: []string{"true"}}}}
		})
		if err := client.ApplyWorkload(test.Context(), bare, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		if getDeployment(test, clientset, "web").Spec.Template.Spec.Containers[0].LivenessProbe != nil {
			test.Error("手で足された liveness は外れるはずです")
		}
	})
}
