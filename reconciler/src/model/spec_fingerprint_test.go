package model

import (
	"regexp"
	"testing"
	"time"

	sharedmodel "github.com/launchs-org/shared/model"
)

// fingerprintRecord は、Fingerprint のテストに使う、すべての項目に値のある Spec の行。
func fingerprintRecord() SpecRecord {
	value := "plain"
	return SpecRecord{
		ImageDigest: "docker.io/library/nginx@sha256:aa", Command: []string{"sh"}, Args: []string{"-c"},
		Env:       []sharedmodel.EnvRecord{{Name: "A", Value: &value}, {Name: "S", Secret: true, Ciphertext: "cipher-1", KeyID: "k1"}},
		Files:     []sharedmodel.FileRecord{{Path: "/a", Content: &value}},
		Ports:     []sharedmodel.PortRecord{{Name: "http", Port: 80, Protocol: "http"}},
		CPUMillis: 250, MemoryMiB: 256, EphemeralStorageMiB: 1024, StopGraceSeconds: 30, DeployTimeoutSeconds: 300,
		CreatedAt: time.Date(2026, 12, 22, 1, 2, 3, 4000, time.UTC),
	}
}

// fingerprintOf は、指紋を求める(失敗はテストの失敗にする)。
func fingerprintOf(test *testing.T, record SpecRecord, version int) string {
	test.Helper()
	got, err := record.Fingerprint(version)
	if err != nil {
		test.Fatalf("指紋を求められませんでした: %v", err)
	}
	return got
}

// TestSpecRecord_Fingerprint は、指紋が、8 桁の 16 進数で、読むたびに同じで、版、作った時刻、env、files が変われば変わることを確かめる。
func TestSpecRecord_Fingerprint(test *testing.T) {
	got := fingerprintOf(test, fingerprintRecord(), 1)
	if !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(got) {
		test.Fatalf("8 桁の 16 進数のはずが %q でした", got)
	}
	if again := fingerprintOf(test, fingerprintRecord(), 1); again != got {
		test.Errorf("同じ行は同じ指紋のはずが %s と %s でした", got, again)
	}
	test.Run("時刻の書き方(タイムゾーン)が違っても、同じ時刻なら同じ", func(test *testing.T) {
		moved := fingerprintRecord()
		moved.CreatedAt = moved.CreatedAt.In(time.FixedZone("JST", 9*3600))
		if fingerprintOf(test, moved, 1) != got {
			test.Error("同じ時刻は同じ指紋のはずです")
		}
	})
	test.Run("版の番号が違えば変わる", func(test *testing.T) {
		if fingerprintOf(test, fingerprintRecord(), 2) == got {
			test.Error("版が違えば指紋も違うはずです")
		}
	})
	test.Run("env の並び順が違えば変わる(保存された順のまま使う)", func(test *testing.T) {
		record := fingerprintRecord()
		record.Env[0], record.Env[1] = record.Env[1], record.Env[0]
		if fingerprintOf(test, record, 1) == got {
			test.Error("並び順が違えば指紋も違うはずです")
		}
	})
	changing := map[string]func(record *SpecRecord){
		"env の暗号文": func(record *SpecRecord) { record.Env[1].Ciphertext = "cipher-2" },
		"env の値":   func(record *SpecRecord) { *record.Env[0].Value = "other" },
		"files":    func(record *SpecRecord) { record.Files[0].Path = "/b" },
		"作った時刻":    func(record *SpecRecord) { record.CreatedAt = record.CreatedAt.Add(time.Microsecond) },
	}
	for name, mutate := range changing {
		test.Run(name+"が違えば変わる", func(test *testing.T) {
			record := fingerprintRecord()
			mutate(&record)
			if fingerprintOf(test, record, 1) == got {
				test.Error("項目が違えば指紋も違うはずです")
			}
		})
	}
}

// TestSpecRecord_FingerprintIgnoresOtherFields は、イメージやポートなどほかの項目が変わっても指紋が変わらないことを確かめる。
// 後の段階で Spec に項目を足しても、動いている Workload の ConfigMap と Secret の名前が変わらないようにするため。
func TestSpecRecord_FingerprintIgnoresOtherFields(test *testing.T) {
	got := fingerprintOf(test, fingerprintRecord(), 1)
	ignored := map[string]func(record *SpecRecord){
		"イメージ":     func(record *SpecRecord) { record.ImageDigest += "x" },
		"command":  func(record *SpecRecord) { record.Command = []string{"bash"} },
		"args":     func(record *SpecRecord) { record.Args = nil },
		"ports":    func(record *SpecRecord) { record.Ports[0].Port = 81 },
		"CPU":      func(record *SpecRecord) { record.CPUMillis++ },
		"メモリ":      func(record *SpecRecord) { record.MemoryMiB++ },
		"一時的なディスク": func(record *SpecRecord) { record.EphemeralStorageMiB++ },
		"止める猶予":    func(record *SpecRecord) { record.StopGraceSeconds++ },
		"ヘルスチェック": func(record *SpecRecord) {
			record.HealthCheck = &sharedmodel.HealthCheckRecord{Liveness: &sharedmodel.ProbeRecord{Type: "tcp", Port: "http", PeriodSeconds: 10}}
		},
		"デプロイの待ち時間": func(record *SpecRecord) { record.DeployTimeoutSeconds++ },
	}
	for name, mutate := range ignored {
		test.Run(name+"が違っても変わらない", func(test *testing.T) {
			record := fingerprintRecord()
			mutate(&record)
			if fingerprintOf(test, record, 1) != got {
				test.Error("指紋に入れない項目のはずです")
			}
		})
	}
}
