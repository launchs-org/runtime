package model

import (
	"errors"
	"strings"
	"testing"

	"github.com/launchs-org/reconciler/base/rule"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// testCipher は、テストに使う鍵の暗号化と復号の道具(32 バイトの鍵を base64 にしたもの)。
func testCipher(test *testing.T) *secret.Cipher {
	test.Helper()
	cipher, err := secret.NewCipher("MDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDA=")
	if err != nil {
		test.Fatal(err)
	}
	return cipher
}

// TestWorkloadRecord_Action は、Tenant と Workload の状態から、この回に行うことが決まることを確かめる。
func TestWorkloadRecord_Action(test *testing.T) {
	cases := []struct {
		name   string
		record WorkloadRecord
		want   rule.Action
	}{
		{"Tenant が ready なら反映する", WorkloadRecord{TenantReady: true}, rule.ActionApply},
		{"Tenant が ready でなければ反映しない(通信の制限と上限が無いまま動かさないため)", WorkloadRecord{TenantReady: false}, rule.ActionSkip},
		{"削除は Tenant が ready になるのを待たない", WorkloadRecord{DeleteRequested: true, TenantReady: false}, rule.ActionDelete},
		{"削除は Tenant が ready でも行う", WorkloadRecord{DeleteRequested: true, TenantReady: true}, rule.ActionDelete},
		{"Tenant が削除中なら、何もしない(namespace ごと消える)", WorkloadRecord{DeleteRequested: true, TenantReady: true, TenantDeleting: true}, rule.ActionSkip},
		{"Tenant が削除中なら、反映もしない", WorkloadRecord{TenantReady: true, TenantDeleting: true}, rule.ActionSkip},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := testCase.record.Action(); got != testCase.want {
				test.Errorf("%v のはずが %v でした", testCase.want, got)
			}
		})
	}
}

// sealedRecord は、秘密の env と file を暗号化して持つ WorkloadRecord を作る。
func sealedRecord(test *testing.T, cipher *secret.Cipher) WorkloadRecord {
	test.Helper()
	id := "0190a1b2-0000-7000-8000-0000000000aa"
	env, err := cipher.Seal(secret.NewValue("env-secret"), secret.Slot{WorkloadID: id, Version: 1, Kind: secret.SlotEnv, Name: "TOKEN"})
	if err != nil {
		test.Fatal(err)
	}
	file, err := cipher.Seal(secret.NewValue("file-secret"), secret.Slot{WorkloadID: id, Version: 1, Kind: secret.SlotFile, Name: "/etc/key"})
	if err != nil {
		test.Fatal(err)
	}
	plain := "plain-value"
	empty := ""
	return WorkloadRecord{
		ID: "0190a1b2-0000-7000-8000-0000000000aa", TenantID: "t", Name: "web", Count: 2, SpecVersion: 1,
		Spec: &SpecRecord{
			ImageDigest: "docker.io/library/nginx@sha256:aa",
			Env: []sharedmodel.EnvRecord{
				{Name: "PLAIN", Value: &plain},
				{Name: "TOKEN", Secret: true, Ciphertext: env.Ciphertext, KeyID: env.KeyID},
				{Name: "EMPTY", Value: &empty},
			},
			Files: []sharedmodel.FileRecord{{Path: "/etc/key", Secret: true, Ciphertext: file.Ciphertext, KeyID: file.KeyID}},
			Ports: []sharedmodel.PortRecord{{Name: "http", Port: 80, Protocol: "http"}},
		},
	}
}

// TestWorkloadRecord_Restore は、Restore が秘密の値を復号せずに暗号文のまま持つことと、秘密でない値の取り出しを確かめる。
func TestWorkloadRecord_Restore(test *testing.T) {
	cipher := testCipher(test)
	workload, err := sealedRecord(test, cipher).Restore()
	if err != nil {
		test.Fatal(err)
	}
	if workload.Spec.Env[0].Value.Reveal() != "plain-value" || workload.Spec.Env[2].Value.Reveal() != "" {
		test.Errorf("秘密でない値と空文字はそのまま取り出すはずが %+v でした", workload.Spec.Env)
	}
	if workload.Spec.Env[1].Value.Reveal() != "" || workload.Spec.Env[1].Sealed.Ciphertext == "" || workload.Spec.Files[0].Content.Reveal() != "" {
		test.Errorf("秘密の値は復号せず、暗号文のまま持つはずが %+v でした", workload.Spec)
	}
	if !workload.Spec.Env[1].Secret || workload.Spec.Env[0].Secret || workload.Spec.Ports[0].Number != 80 || workload.Count != 2 {
		test.Errorf("秘密の印とポートと台数が戻るはずが %+v でした", workload)
	}
}

// TestWorkload_OpenSecrets は、復号した Workload が返ることと、失敗の扱い、元の Workload を変えないことを確かめる。
func TestWorkload_OpenSecrets(test *testing.T) {
	cipher := testCipher(test)
	test.Run("秘密の値を復号し、元の Workload は変えない", func(test *testing.T) {
		sealed, err := sealedRecord(test, cipher).Restore()
		if err != nil {
			test.Fatal(err)
		}
		opened, err := sealed.OpenSecrets(cipher.Open)
		if err != nil {
			test.Fatal(err)
		}
		if opened.Spec.Env[1].Value.Reveal() != "env-secret" || opened.Spec.Files[0].Content.Reveal() != "file-secret" || opened.Spec.Env[0].Value.Reveal() != "plain-value" {
			test.Errorf("値が戻るはずが %+v でした", opened.Spec)
		}
		if sealed.Spec.Env[1].Value.Reveal() != "" {
			test.Error("元の Workload の値が書き換わっています")
		}
	})
	test.Run("暗号文を別の Workload に写されたら、復号に失敗する。エラーに値は入らない", func(test *testing.T) {
		record := sealedRecord(test, cipher)
		record.ID = "0190a1b2-0000-7000-8000-0000000000bb"
		sealed, err := record.Restore()
		if err != nil {
			test.Fatal(err)
		}
		_, err = sealed.OpenSecrets(cipher.Open)
		if !errors.Is(err, secret.ErrDecrypt) {
			test.Fatalf("ErrDecrypt のはずが %v でした", err)
		}
		if strings.Contains(err.Error(), "env-secret") || strings.Contains(err.Error(), record.Spec.Env[1].Ciphertext) {
			test.Errorf("エラーに値が入っています: %v", err)
		}
	})
	test.Run("ファイルの復号に失敗しても、値は入らない", func(test *testing.T) {
		record := sealedRecord(test, cipher)
		record.Spec.Files[0].Ciphertext = "xxxx"
		sealed, err := record.Restore()
		if err != nil {
			test.Fatal(err)
		}
		if _, err := sealed.OpenSecrets(cipher.Open); err == nil || !strings.Contains(err.Error(), "/etc/key") {
			test.Errorf("ファイルの名前を含む失敗のはずが %v でした", err)
		}
	})
}

// TestWorkloadRecord_RestoreFailures は、Spec が無いとき、読めなかったとき、値が無いときに失敗することを確かめる。
func TestWorkloadRecord_RestoreFailures(test *testing.T) {
	cipher := testCipher(test)
	test.Run("Spec が無ければ ErrSpecMissing、読めなければその理由", func(test *testing.T) {
		if _, err := (WorkloadRecord{}).Restore(); !errors.Is(err, ErrSpecMissing) {
			test.Errorf("ErrSpecMissing のはずが %v でした", err)
		}
		reason := errors.New("jsonb が壊れています")
		if _, err := (WorkloadRecord{SpecError: reason}).Restore(); !errors.Is(err, reason) {
			test.Errorf("読めなかった理由のはずが %v でした", err)
		}
	})
	test.Run("秘密でないのに値が無ければ失敗する", func(test *testing.T) {
		record := sealedRecord(test, cipher)
		record.Spec.Env[0].Value = nil
		if _, err := record.Restore(); !errors.Is(err, ErrPlainValueMissing) {
			test.Errorf("ErrPlainValueMissing のはずが %v でした", err)
		}
	})
	test.Run("秘密でないファイルに値が無ければ失敗する", func(test *testing.T) {
		record := sealedRecord(test, cipher)
		record.Spec.Files = []sharedmodel.FileRecord{{Path: "/a"}}
		if _, err := record.Restore(); !errors.Is(err, ErrPlainValueMissing) {
			test.Errorf("ErrPlainValueMissing のはずが %v でした", err)
		}
	})
}
