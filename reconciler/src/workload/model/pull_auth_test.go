package model

import (
	"errors"
	"testing"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// TestWorkload_OpenSecretsPullAuth は、image_pull_auth の password を、版と username に結び付けた場所で復号することと、
// 元の Workload を変えないことと、復号の失敗を返すことを確かめる。
func TestWorkload_OpenSecretsPullAuth(test *testing.T) {
	record := WorkloadRecord{
		ID: "0190a1b2-0000-7000-8000-0000000000aa", SpecVersion: 2,
		Spec: &SpecRecord{ImagePullAuth: &sharedmodel.ImagePullAuthRecord{Username: "user", Ciphertext: "sealed", KeyID: "key"}},
	}
	workload, err := record.Restore()
	if err != nil || workload.Spec.PullAuth == nil || workload.Spec.PullAuth.Password.Reveal() != "" {
		test.Fatalf("復号せずに持つはずが %+v、%v でした", workload.Spec.PullAuth, err)
	}
	var got secret.Slot
	opened, err := workload.OpenSecrets(func(_ secret.Sealed, slot secret.Slot) (secret.Value, error) {
		got = slot
		return secret.NewValue("pass"), nil
	})
	want := secret.Slot{WorkloadID: record.ID.String(), Version: 2, Kind: secret.SlotImagePullAuth, Name: "user"}
	if err != nil || got != want || opened.Spec.PullAuth.Password.Reveal() != "pass" || workload.Spec.PullAuth.Password.Reveal() != "" {
		test.Errorf("写しに復号するはずが %+v、%v でした", got, err)
	}
	failure := errors.New("復号できない")
	if _, err := workload.OpenSecrets(func(secret.Sealed, secret.Slot) (secret.Value, error) { return secret.Value{}, failure }); !errors.Is(err, failure) {
		test.Errorf("失敗を返すはずが %v でした", err)
	}
}
