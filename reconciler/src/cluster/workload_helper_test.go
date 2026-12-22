package cluster

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// testKey は、テストの暗号化に使う鍵(32 バイトを base64 にしたもの)。
const testKey = "MDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDA="

// testUID は、偽物の Kubernetes が Deployment に付ける UID。ConfigMap と Secret の名前に先頭の 8 文字が入る。
const testUID = types.UID("deadbeef-0000-4000-8000-000000000000")

// testCipher は、テストの鍵の暗号化と復号の道具。
func testCipher() *secret.Cipher {
	cipher, err := secret.NewCipher(testKey)
	if err != nil {
		panic(err) // 固定の鍵なので、失敗するのはテストの書き間違い
	}
	return cipher
}

// testSealed は、テストの Workload の秘密の値を、本物と同じ場所の指定で暗号化する。
func testSealed(kind secret.SlotKind, name, plain string) secret.Sealed {
	return testSealedVersion(1, kind, name, plain)
}

// testSealedVersion は、版を指定して暗号化する(暗号文は、版にも結び付くため、版を上げるテストでは作り直す)。
func testSealedVersion(version int, kind secret.SlotKind, name, plain string) secret.Sealed {
	workload := testWorkloadID()
	sealed, err := testCipher().Seal(secret.NewValue(plain), secret.Slot{WorkloadID: workload, Version: version, Kind: kind, Name: name})
	if err != nil {
		panic(err)
	}
	return sealed
}

// testWorkloadID は、テストの Workload の ID。
func testWorkloadID() string { return "0190a1b2-0000-7000-8000-0000000000aa" }

// testOpened は、秘密の値を復号した、テストの Workload を返す。ConfigMap と Secret の中身を確かめるのに使う。
func testOpened() model.Workload {
	opened, err := testWorkload().OpenSecrets(testCipher().Open)
	if err != nil {
		panic(err)
	}
	return opened
}

// testWorkload は、manifest のテストに使う、決まった Workload。秘密の値は暗号文のまま(復号は cluster が作る直前に行う)。
// 秘密でない env と files、秘密の env と files、ポート、$ を含む command と args をすべて持つ。
func testWorkload() model.Workload {
	return model.Workload{
		ID: sharedmodel.WorkloadID(testWorkloadID()), TenantID: testTenant().ID, Name: "web", Count: 2, RestartGeneration: 3,
		Spec: model.Spec{
			Version: 1, Fingerprint: "0f1e2d3c", ImageDigest: "docker.io/library/nginx@sha256:0000000000000000000000000000000000000000000000000000000000000001",
			Command: []string{"sh", "-c"}, Args: []string{"echo $(HOME) $$ $FOO"},
			Env: []model.EnvItem{
				{Name: "PLAIN", Value: secret.NewValue("plain-value")},
				{Name: "TOKEN", Secret: true, Sealed: testSealed(secret.SlotEnv, "TOKEN", "secret-value")},
				{Name: "REF", Value: secret.NewValue("$(PLAIN)")},
			},
			Files: []model.FileItem{
				{Path: "/etc/app/config.txt", Content: secret.NewValue("config-body")},
				{Path: "/etc/app/key.pem", Secret: true, Sealed: testSealed(secret.SlotFile, "/etc/app/key.pem", "key-body")},
			},
			Ports: []model.Port{{Name: "http", Number: 80, Protocol: "http"}, {Name: "dns", Number: 53, Protocol: "udp"}},
			// readiness は http、liveness は $ を含む command(コンテナに渡るときに $$ になる)
			Readiness: &model.Probe{Type: "http", Port: 80, Path: "/ready", InitialDelaySeconds: 2, PeriodSeconds: 10, TimeoutSeconds: 1, FailureThreshold: 3},
			Liveness:  &model.Probe{Type: "command", Command: []string{"sh", "-c", "test -f $HOME/ok"}, PeriodSeconds: 20, TimeoutSeconds: 2, FailureThreshold: 5},
			CPUMillis: 250, MemoryMiB: 256, EphemeralStorageMiB: 1024, StopGraceSeconds: 30, DeployTimeoutSeconds: 300,
		},
	}
}

// testOwner は、持ち主の Deployment(UID だけが要る)。
func testOwner() *appsv1.Deployment {
	owner := &appsv1.Deployment{}
	owner.Name = "web"
	owner.UID = testUID
	return owner
}

// alwaysWanted は、作ってよいと答える CreateGuard。
func alwaysWanted(context.Context) (bool, error) { return true, nil }

// testOpen は、テストの鍵で復号する関数。
func testOpen(sealed secret.Sealed, slot secret.Slot) (secret.Value, error) {
	return testCipher().Open(sealed, slot)
}

// failingOpen は、必ず復号に失敗する関数(鍵が違うか、暗号文が壊れている場合の代わり)。
func failingOpen(secret.Sealed, secret.Slot) (secret.Value, error) {
	return secret.Value{}, secret.ErrDecrypt
}

// testWorkloadVersion は、版を上げた Workload を返す(秘密の値も、その版の場所で暗号化し直す)。
func testWorkloadVersion(version int) model.Workload {
	workload := testWorkload()
	workload.Spec.Version = version
	workload.Spec.Fingerprint = fmt.Sprintf("0f1e2d3%d", version)
	workload.Spec.Env[1].Sealed = testSealedVersion(version, secret.SlotEnv, "TOKEN", "secret-value")
	workload.Spec.Files[1].Sealed = testSealedVersion(version, secret.SlotFile, "/etc/app/key.pem", "key-body")
	return workload
}
