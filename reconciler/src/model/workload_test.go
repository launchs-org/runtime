package model

import (
	"errors"
	"strings"
	"testing"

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
		want   WorkloadAction
	}{
		{"Tenant が ready なら反映する", WorkloadRecord{TenantReady: true}, WorkloadApply},
		{"Tenant が ready でなければ反映しない(通信の制限と上限が無いまま動かさないため)", WorkloadRecord{TenantReady: false}, WorkloadSkip},
		{"削除は Tenant が ready になるのを待たない", WorkloadRecord{DeleteRequested: true, TenantReady: false}, WorkloadDelete},
		{"削除は Tenant が ready でも行う", WorkloadRecord{DeleteRequested: true, TenantReady: true}, WorkloadDelete},
		{"Tenant が削除中なら、何もしない(namespace ごと消える)", WorkloadRecord{DeleteRequested: true, TenantReady: true, TenantDeleting: true}, WorkloadSkip},
		{"Tenant が削除中なら、反映もしない", WorkloadRecord{TenantReady: true, TenantDeleting: true}, WorkloadSkip},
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
			Env: []EnvRecord{
				{Name: "PLAIN", Value: &plain},
				{Name: "TOKEN", Secret: true, Ciphertext: env.Ciphertext, KeyID: env.KeyID},
				{Name: "EMPTY", Value: &empty},
			},
			Files: []FileRecord{{Path: "/etc/key", Secret: true, Ciphertext: file.Ciphertext, KeyID: file.KeyID}},
			Ports: []PortRecord{{Name: "http", Port: 80, Protocol: "http"}},
		},
	}
}

// TestWorkloadRecord_Restore は、秘密の値の復号と、秘密でない値の取り出し、失敗の扱いを確かめる。
func TestWorkloadRecord_Restore(test *testing.T) {
	cipher := testCipher(test)
	test.Run("秘密の値を復号し、秘密でない値と空文字はそのまま取り出す", func(test *testing.T) {
		workload, err := sealedRecord(test, cipher).Restore(cipher.Open)
		if err != nil {
			test.Fatal(err)
		}
		if workload.Spec.Env[0].Value.Reveal() != "plain-value" || workload.Spec.Env[1].Value.Reveal() != "env-secret" ||
			workload.Spec.Env[2].Value.Reveal() != "" || workload.Spec.Files[0].Content.Reveal() != "file-secret" {
			test.Errorf("値が戻るはずが %+v でした", workload.Spec)
		}
		if !workload.Spec.Env[1].Secret || workload.Spec.Env[0].Secret || workload.Spec.Ports[0].Number != 80 || workload.Count != 2 {
			test.Errorf("秘密の印とポートと台数が戻るはずが %+v でした", workload)
		}
	})
	test.Run("暗号文を別の Workload に写されたら、復号に失敗する。エラーに値は入らない", func(test *testing.T) {
		record := sealedRecord(test, cipher)
		record.ID = "0190a1b2-0000-7000-8000-0000000000bb"
		_, err := record.Restore(cipher.Open)
		if !errors.Is(err, secret.ErrDecrypt) {
			test.Fatalf("ErrDecrypt のはずが %v でした", err)
		}
		if strings.Contains(err.Error(), "env-secret") || strings.Contains(err.Error(), record.Spec.Env[1].Ciphertext) {
			test.Errorf("エラーに値が入っています: %v", err)
		}
	})
}

// TestWorkloadRecord_RestoreFailures は、Spec が無いとき、読めなかったとき、値が無いときに失敗することを確かめる。
func TestWorkloadRecord_RestoreFailures(test *testing.T) {
	cipher := testCipher(test)
	test.Run("Spec が無ければ ErrSpecMissing、読めなければその理由", func(test *testing.T) {
		if _, err := (WorkloadRecord{}).Restore(testCipher(test).Open); !errors.Is(err, ErrSpecMissing) {
			test.Errorf("ErrSpecMissing のはずが %v でした", err)
		}
		reason := errors.New("jsonb が壊れています")
		if _, err := (WorkloadRecord{SpecError: reason}).Restore(testCipher(test).Open); !errors.Is(err, reason) {
			test.Errorf("読めなかった理由のはずが %v でした", err)
		}
	})
	test.Run("秘密でないのに値が無ければ失敗する", func(test *testing.T) {
		record := sealedRecord(test, cipher)
		record.Spec.Env[0].Value = nil
		if _, err := record.Restore(cipher.Open); !errors.Is(err, ErrSecretValueMissing) {
			test.Errorf("ErrSecretValueMissing のはずが %v でした", err)
		}
	})
}

// TestWorkload_ConfigName は、ConfigMap と Secret の名前が <name>-v<版> になることを確かめる。
func TestWorkload_ConfigName(test *testing.T) {
	workload := Workload{Name: "api", Spec: Spec{Version: 3}}
	if workload.ConfigName() != "api-v3" {
		test.Errorf("api-v3 のはずが %s でした", workload.ConfigName())
	}
}
