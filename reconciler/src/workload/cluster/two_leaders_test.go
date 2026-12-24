package cluster

import (
	"context"
	"errors"
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clienttesting "k8s.io/client-go/testing"

	sharedmodel "github.com/launchs-org/shared/model"
)

// TestClient_TwoLeaders は、リーダーが2台重なり、同じ Deployment を同時に置き換えても、後から書いた方が失敗し、先の結果を上書きしないことを確かめる。
func TestClient_TwoLeaders(test *testing.T) {
	first, clientset := newWorkloadClient()
	if err := first.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	api := clientset.AppsV1().Deployments(testWorkload().Namespace())

	test.Run("判断の後に、もう1台が置き換えていたら、置き換えない", func(test *testing.T) {
		overtaken := func(ctx context.Context) (bool, error) {
			return true, first.ApplyWorkload(ctx, testWorkloadVersion(3), testOpen, fixture.AlwaysWanted)
		}
		if err := first.ApplyWorkload(test.Context(), testWorkloadVersion(2), testOpen, overtaken); !errors.Is(err, ErrDeploymentChanged) {
			test.Errorf("ErrDeploymentChanged のはずが %v でした", err)
		}
	})
	test.Run("読み直した後、書く直前に、もう1台が置き換えていたら、Conflict になる", func(test *testing.T) {
		overtake := true
		clientset.PrependReactor("update", "deployments", func(action clienttesting.Action) (bool, runtime.Object, error) {
			if !overtake {
				return false, nil, nil
			}
			overtake = false
			// 偽物は呼び出しの間ロックを持つので、もう1台の更新は、保存先を直接書き換えて表す
			stored, err := clientset.Tracker().Get(action.GetResource(), action.GetNamespace(), testWorkload().Name)
			if err != nil {
				return true, nil, err
			}
			updated := stored.(*appsv1.Deployment).DeepCopy()
			updated.ResourceVersion = nextVersion(updated.ResourceVersion)
			updated.Spec.Template.Labels[sharedmodel.LabelSpecVersion] = "5"
			return false, nil, clientset.Tracker().Update(action.GetResource(), updated, action.GetNamespace())
		})
		if err := first.ApplyWorkload(test.Context(), testWorkloadVersion(4), testOpen, fixture.AlwaysWanted); !apierrors.IsConflict(err) {
			test.Errorf("Conflict のはずが %v でした", err)
		}
		current, err := api.Get(test.Context(), testWorkload().Name, metav1.GetOptions{})
		if err != nil || current.Spec.Template.Labels[sharedmodel.LabelSpecVersion] != "5" {
			test.Errorf("先に書いた版 5 が残るはずが %v、%v でした", current.Spec.Template.Labels, err)
		}
	})
}
