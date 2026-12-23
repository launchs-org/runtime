package model

import (
	"errors"
	"strings"
	"testing"

	"github.com/launchs-org/runner/base/rule"

	"github.com/launchs-org/shared/secret"
)

// fakeSealer は、暗号化の偽物。値を逆さにして「暗号文」にし、呼ばれた値を記録する。
type fakeSealer struct {
	sealed []string
	slots  []secret.Slot // 暗号化した置き場所
	err    error
}

// Seal は値と置き場所を記録して、暗号文の形の値を返す。
func (fake *fakeSealer) Seal(value secret.Value, slot secret.Slot) (secret.Sealed, error) {
	if fake.err != nil {
		return secret.Sealed{}, fake.err
	}
	fake.sealed = append(fake.sealed, value.Reveal())
	fake.slots = append(fake.slots, slot)
	return secret.Sealed{Ciphertext: "sealed-" + strings.Repeat("x", len(value.Reveal())), KeyID: "key-1"}, nil
}

// secretSpec は、秘密の値と普通の値を持つ Spec を作る。
func secretSpec(test *testing.T) Spec {
	test.Helper()
	input := validSpecInput()
	input.Env = []EnvInput{{Name: "PLAIN", Value: plain("visible")}, {Name: "TOKEN", Value: plain("s3cr3t"), Secret: true}}
	input.Files = []FileInput{{Path: "/etc/a", Content: plain("file-visible")}, {Path: "/etc/b", Content: plain("file-s3cr3t"), Secret: true}}
	input.Ports = []PortInput{{Name: "web", Port: 80, Protocol: "http"}}
	spec, err := NewSpec("spec", input, testLimits())
	if err != nil {
		test.Fatal(err)
	}
	return spec.Publish(1, rule.ImageDigest("docker.io/library/nginx@sha256:abc"), testNow())
}

// TestSpec_Record は、秘密の値だけが暗号化され、平文が記録に入らないことを確かめる。
func TestSpec_Record(test *testing.T) {
	fake := &fakeSealer{}
	record, err := secretSpec(test).Record("workload-1", fake.Seal)
	if err != nil {
		test.Fatal(err)
	}
	if len(fake.sealed) != 2 || fake.sealed[0] != "s3cr3t" || fake.sealed[1] != "file-s3cr3t" {
		test.Errorf("暗号化されるのは秘密の値だけのはずが %v でした", fake.sealed)
	}
	checkEnvRecords(test, record)
	file := record.Files[1]
	if file.Content != nil || !file.Secret || file.Ciphertext == "" {
		test.Errorf("秘密の file は暗号文だけを持つはずが %+v でした", file)
	}
	if record.Ports[0].Name != "web" || record.WorkloadID != "workload-1" || record.Version != 1 || record.ImageDigest == "" {
		test.Errorf("他の項目が写っていません: %+v", record)
	}
}

// checkEnvRecords は、記録の env で、秘密でないものは値をそのまま、秘密のものは暗号文だけを持つことを確かめる。
func checkEnvRecords(test *testing.T, record SpecRecord) {
	test.Helper()
	if record.Env[0].Value == nil || *record.Env[0].Value != "visible" || record.Env[0].Secret {
		test.Errorf("秘密でない env は値をそのまま持つはずが %+v でした", record.Env[0])
	}
	token := record.Env[1]
	if token.Value != nil || !token.Secret || token.Ciphertext == "" || token.KeyID != "key-1" {
		test.Errorf("秘密の env は暗号文だけを持つはずが %+v でした", token)
	}
}

// TestSpec_RecordSealFailure は、暗号化に失敗したとき、秘密の値がエラーの文に入らないことを確かめる。
func TestSpec_RecordSealFailure(test *testing.T) {
	fake := &fakeSealer{err: errors.New("暗号化に失敗")}
	_, err := secretSpec(test).Record("workload-1", fake.Seal)
	if err == nil {
		test.Fatal("失敗するはずです")
	}
	if strings.Contains(err.Error(), "s3cr3t") {
		test.Errorf("エラーの文に秘密の値が入っています: %v", err)
	}
}

// TestSpec_Restore は、DB の行から戻した Spec が、秘密の値を持たず、応答で値を返さないことを確かめる。
func TestSpec_Restore(test *testing.T) {
	fake := &fakeSealer{}
	record, err := secretSpec(test).Record("workload-1", fake.Seal)
	if err != nil {
		test.Fatal(err)
	}
	restored := RestoreSpec(record)
	if value, ok := restored.Env()[0].PlainValue(); !ok || value != "visible" {
		test.Errorf("秘密でない env の値が戻るはずが %q、%v でした", value, ok)
	}
	if value, ok := restored.Env()[1].PlainValue(); ok || value != "" {
		test.Errorf("秘密の env は値を返さないはずが %q、%v でした", value, ok)
	}
	if restored.Env()[1].Secret().Reveal() != "" || restored.Files()[1].Secret().Reveal() != "" {
		test.Error("復号していないので、秘密の値は空のはずです")
	}
	checkRestoredFiles(test, restored)
	checkRestoredBasics(test, restored)
}

// checkRestoredBasics は、DB の行から戻した Spec の、ポートと他の項目を確かめる。
func checkRestoredBasics(test *testing.T, restored Spec) {
	test.Helper()
	if len(restored.Ports()) != 1 || restored.Ports()[0].Number() != 80 || restored.Ports()[0].Protocol() != ProtocolHTTP || restored.Ports()[0].Name() != "web" {
		test.Errorf("ポートが戻りません: %+v", restored.Ports())
	}
	if restored.Version() != 1 || restored.Resources().MemoryMiB != 256 || restored.Command() != nil {
		test.Errorf("他の項目が戻りません: %+v", restored)
	}
}

// checkRestoredFiles は、DB の行から戻した Spec の files で、秘密でないものだけ中身が戻ることを確かめる。
func checkRestoredFiles(test *testing.T, restored Spec) {
	test.Helper()
	if content, ok := restored.Files()[0].PlainContent(); !ok || content != "file-visible" {
		test.Errorf("秘密でない file の中身が戻るはずが %q でした", content)
	}
	if _, ok := restored.Files()[1].PlainContent(); ok {
		test.Error("秘密の file は中身を返さないはずです")
	}
}
