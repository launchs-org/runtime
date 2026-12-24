package cluster

import (
	"fmt"
	"strings"
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	corev1 "k8s.io/api/core/v1"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TestWorkloadManifest_Golden は、Deployment、ConfigMap、Secret、Service が正解のファイルと一致することを確かめる。
// 作り方を変えると正解のファイルも変わるので、変更が差分として見える(manifest のハッシュも変わるため)。
func TestWorkloadManifest_Golden(test *testing.T) {
	workload := testWorkload()
	test.Run("Deployment: selector は workload-id だけ、メモリと一時的なディスクは requests と limits が同じ", func(test *testing.T) {
		fixture.AssertGolden(test, "deployment", deploymentManifest(workload, "gvisor", workload.Count, "web-v1-deadbeef"))
	})
	test.Run("Deployment: RuntimeClass が空なら付けない", func(test *testing.T) {
		manifest := deploymentManifest(workload, "", workload.Count, "web-v1-deadbeef")
		if manifest.Spec.Template.Spec.RuntimeClassName != nil {
			test.Errorf("RuntimeClass を付けないはずが %v でした", *manifest.Spec.Template.Spec.RuntimeClassName)
		}
	})
	test.Run("ConfigMap: 秘密でないものだけ、immutable、持ち主つき", func(test *testing.T) {
		fixture.AssertGolden(test, "configmap", configMapManifest(testOpened(), testOwner()))
	})
	test.Run("Secret: 秘密のものだけ、immutable、持ち主つき", func(test *testing.T) {
		manifest := secretManifest(testOpened(), testOwner())
		// 正解のファイルには、値を書かない(値を書くと、秘密の値の検出に引っかかり、値の書き方に正解のファイルが縛られるため)。
		// 値の中身は、下で別に確かめる。正解のファイルには、キーと値の長さを書く
		redacted := manifest.DeepCopy()
		redacted.Data = nil
		redacted.StringData = map[string]string{}
		for key, value := range manifest.Data {
			redacted.StringData[key] = fmt.Sprintf("%d バイト", len(value))
		}
		fixture.AssertGolden(test, "secret", redacted)
		if string(manifest.Data["env-1"]) != "secret-value" || string(manifest.Data["file-1"]) != "key-body" || len(manifest.Data) != 2 {
			test.Errorf("Secret に秘密の env と file だけが入るはずが %d 項目でした", len(manifest.Data))
		}
	})
	test.Run("Service: ポートと targetPort は通信の種類と番号の名前、http は TCP", func(test *testing.T) {
		fixture.AssertGolden(test, "service", serviceManifest(workload, testOwner()))
	})
}

// TestWorkloadManifest_Pod は、Pod の安全の設定と値の渡し方の決まりを確かめる(正解のファイルとは別に、決まりそのものを見る)。
func TestWorkloadManifest_Pod(test *testing.T) {
	workload := testWorkload()
	pod := deploymentManifest(workload, "gvisor", workload.Count, "web-v1-deadbeef").Spec.Template.Spec
	container := pod.Containers[0]

	test.Run("ServiceAccount のトークンと Service の環境変数を渡さず、seccomp を RuntimeDefault にする", func(test *testing.T) {
		if *pod.AutomountServiceAccountToken || *pod.EnableServiceLinks || pod.SecurityContext.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault {
			test.Errorf("安全の設定が足りません: %+v", pod)
		}
	})
	test.Run("command と args の $ は $$ になる", func(test *testing.T) {
		if container.Args[0] != "echo $$(HOME) $$$$ $$FOO" {
			test.Errorf("$ が $$ になるはずが %q でした", container.Args[0])
		}
	})
}

// TestWorkloadManifest_Values は、env と files が、並び順のまま、値を直接書かない参照で渡ることを確かめる。
func TestWorkloadManifest_Values(test *testing.T) {
	workload := testWorkload()
	pod := deploymentManifest(workload, "gvisor", workload.Count, "web-v1-deadbeef").Spec.Template.Spec
	container := pod.Containers[0]

	test.Run("env は並び順のまま、値はすべて参照で、直接書かない", func(test *testing.T) {
		wantNames := []string{"PLAIN", "TOKEN", "REF"}
		for index, item := range container.Env {
			if item.Name != wantNames[index] || item.Value != "" || item.ValueFrom == nil {
				test.Errorf("%d 番目は %s の参照のはずが %+v でした", index, wantNames[index], item)
			}
		}
		if container.Env[1].ValueFrom.SecretKeyRef == nil || container.Env[0].ValueFrom.ConfigMapKeyRef == nil {
			test.Error("秘密は Secret、秘密でないものは ConfigMap を指すはずです")
		}
	})
	test.Run("files は subPath で読み取り専用", func(test *testing.T) {
		for _, mount := range container.VolumeMounts {
			if !mount.ReadOnly || !strings.HasPrefix(mount.SubPath, "file-") {
				test.Errorf("subPath の読み取り専用のはずが %+v でした", mount)
			}
		}
		if len(container.VolumeMounts) != 2 || len(pod.Volumes) != 2 {
			test.Errorf("ConfigMap と Secret の2つのはずが %d、%d でした", len(container.VolumeMounts), len(pod.Volumes))
		}
	})
}

// TestWorkloadManifest_Container は、ポートの名前と、CPU、メモリ、一時的なディスクの決まりを確かめる。
func TestWorkloadManifest_Container(test *testing.T) {
	workload := testWorkload()
	container := deploymentManifest(workload, "gvisor", workload.Count, "web-v1-deadbeef").Spec.Template.Spec.Containers[0]

	test.Run("コンテナのポートの名前は、通信の種類(t か u)と番号で、Service のポートの名前と targetPort も同じ", func(test *testing.T) {
		wantNames := map[string]string{"http": "t80", "dns": "u53"}
		service := serviceManifest(workload, testOwner())
		for index, port := range workload.Spec.Ports {
			want := wantNames[port.Name]
			if got := container.Ports[index].Name; got != want || len(got) > 15 {
				test.Errorf("ポート %s の名前は %s のはずが %q でした", port.Name, want, got)
			}
			if service.Spec.Ports[index].Name != want {
				test.Errorf("ポート %s の Service のポートの名前は %s のはずが %q でした", port.Name, want, service.Spec.Ports[index].Name)
			}
			if got := service.Spec.Ports[index].TargetPort.StrVal; got != want {
				test.Errorf("ポート %s の targetPort は %s のはずが %q でした", port.Name, want, got)
			}
		}
	})
	test.Run("同じ番号の TCP と UDP のポートは、名前が違うので別々に引ける", func(test *testing.T) {
		same := testWorkload()
		same.Spec.Ports = []model.Port{{Name: "web", Number: 53, Protocol: "tcp"}, {Name: "dns", Number: 53, Protocol: "udp"}}
		ports := deploymentManifest(same, "", 1, "web-v1-x").Spec.Template.Spec.Containers[0].Ports
		if len(ports) != 2 || ports[0].Name != "t53" || ports[1].Name != "u53" {
			test.Errorf("t53 と u53 のはずが %+v でした", ports)
		}
	})
	test.Run("CPU は requests だけ、メモリと一時的なディスクは requests と limits が同じ", func(test *testing.T) {
		resources := container.Resources
		if _, found := resources.Limits[corev1.ResourceCPU]; found {
			test.Error("CPU の上限は付けない決まりです")
		}
		for _, name := range []corev1.ResourceName{corev1.ResourceMemory, corev1.ResourceEphemeralStorage} {
			if resources.Requests[name] != resources.Limits[name] {
				test.Errorf("%s の requests と limits が同じはずが %v と %v でした", name, resources.Requests[name], resources.Limits[name])
			}
		}
	})
}

// TestWorkloadManifest_NoConfigWhenEmpty は、中身が無ければ ConfigMap と Secret と Service を作らないことを確かめる。
func TestWorkloadManifest_NoConfigWhenEmpty(test *testing.T) {
	workload := testOpened()
	workload.Spec.Env, workload.Spec.Files, workload.Spec.Ports = nil, nil, nil
	if configMapManifest(workload, testOwner()) != nil || secretManifest(workload, testOwner()) != nil || serviceManifest(workload, testOwner()) != nil {
		test.Error("中身が無ければ作らないはずです")
	}
	// 秘密だけなら Secret だけ
	workload = testOpened()
	workload.Spec.Env = workload.Spec.Env[1:2]
	workload.Spec.Files = nil
	if configMapManifest(workload, testOwner()) != nil || secretManifest(workload, testOwner()) == nil {
		test.Error("秘密だけなら Secret だけのはずです")
	}
}

// TestWorkloadManifest_Labels は、Workload のものすべてに、実行基盤の印と ID のラベルが付き、Pod には版も付くことを確かめる。
func TestWorkloadManifest_Labels(test *testing.T) {
	workload := testWorkload()
	deployment := deploymentManifest(workload, "", workload.Count, "web-v1-deadbeef")
	for name, labels := range map[string]map[string]string{
		"deployment": deployment.Labels, "pod": deployment.Spec.Template.Labels,
		"configmap": configMapManifest(testOpened(), testOwner()).Labels, "secret": secretManifest(testOpened(), testOwner()).Labels,
		"service": serviceManifest(workload, testOwner()).Labels,
	} {
		if labels[sharedmodel.LabelManagedBy] != "runner" || labels[sharedmodel.LabelTenantID] != workload.TenantID.String() ||
			labels[sharedmodel.LabelWorkloadID] != workload.ID.String() {
			test.Errorf("%s にラベルが足りません: %v", name, labels)
		}
	}
	if deployment.Spec.Template.Labels[sharedmodel.LabelSpecVersion] != "1" {
		test.Error("Pod のひな形に版のラベルが付くはずです")
	}
}

// TestWorkloadManifest_Hash は、同じ入力なら同じハッシュ、中身が変われば違うハッシュになることを確かめる。
func TestWorkloadManifest_Hash(test *testing.T) {
	hashOf := func(mutate func(workload *model.Workload)) string {
		workload := testWorkload()
		if mutate != nil {
			mutate(&workload)
		}
		hash, err := contentHash(workload, "gvisor", "web-v1-deadbeef")
		if err != nil {
			test.Fatal(err)
		}
		return hash
	}
	base := hashOf(nil)
	if base != hashOf(nil) {
		test.Error("同じ入力なら同じハッシュのはずです")
	}
	if base != hashOf(func(workload *model.Workload) { workload.Count = 3 }) {
		test.Error("台数だけが変わってもハッシュは同じのはずです(台数は replicas で比べる)")
	}
	if base == hashOf(func(workload *model.Workload) { workload.Spec.Version = 2 }) {
		test.Error("版が変われば(ConfigMap の名前が変わるので)ハッシュも変わるはずです")
	}
}
