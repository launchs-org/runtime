package cluster

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TestJobManifest_Profile は、profile の有無で、Job の違いが seccomp だけであることを確かめる。
func TestJobManifest_Profile(test *testing.T) {
	plain := model.Workload{Name: "build", Spec: model.Spec{ImageDigest: "example.com/image@sha256:abc"}}
	relaxed := plain
	relaxed.Spec.Profile = sharedmodel.ProfileRootlessBuild

	without := jobManifest(plain, "")
	with := jobManifest(relaxed, "")

	if got := without.Spec.Template.Spec.SecurityContext.SeccompProfile.Type; got != corev1.SeccompProfileTypeRuntimeDefault {
		test.Errorf("指定が無ければ RuntimeDefault のはずが %s", got)
	}
	got := with.Spec.Template.Spec.SecurityContext.SeccompProfile
	if got.Type != corev1.SeccompProfileTypeLocalhost || got.LocalhostProfile == nil || *got.LocalhostProfile != "launchs/rootless-build.json" {
		test.Errorf("Localhost の launchs/rootless-build.json のはずが %+v", got)
	}
	with.Spec.Template.Spec.SecurityContext.SeccompProfile = without.Spec.Template.Spec.SecurityContext.SeccompProfile
	if !equality.Semantic.DeepEqual(without, with) {
		test.Error("seccomp の他にも違いがあります")
	}
}
