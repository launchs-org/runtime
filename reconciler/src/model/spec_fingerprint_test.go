package model

import (
	"reflect"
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

// TestSpecRecord_Fingerprint は、行の指紋が、8 桁の 16 進数で、読むたびに同じで、どの項目が変わっても変わることを確かめる。
func TestSpecRecord_Fingerprint(test *testing.T) {
	base := fingerprintRecord()
	got := base.Fingerprint(1)
	if !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(got) {
		test.Fatalf("8 桁の 16 進数のはずが %q でした", got)
	}
	if again := fingerprintRecord().Fingerprint(1); again != got {
		test.Errorf("同じ行は同じ指紋のはずが %s と %s でした", got, again)
	}
	test.Run("時刻の書き方(タイムゾーン)が違っても、同じ時刻なら同じ", func(test *testing.T) {
		moved := fingerprintRecord()
		moved.CreatedAt = moved.CreatedAt.In(time.FixedZone("JST", 9*3600))
		if moved.Fingerprint(1) != got {
			test.Error("同じ時刻は同じ指紋のはずです")
		}
	})
	test.Run("env の並び順が違えば変わる(保存された順のまま使う)", func(test *testing.T) {
		record := fingerprintRecord()
		record.Env[0], record.Env[1] = record.Env[1], record.Env[0]
		if record.Fingerprint(1) == got {
			test.Error("並び順が違えば指紋も違うはずです")
		}
	})
	test.Run("版の番号が違えば変わる", func(test *testing.T) {
		if base.Fingerprint(2) == got {
			test.Error("版が違えば指紋も違うはずです")
		}
	})
	mutations := map[string]func(record *SpecRecord){
		"イメージ":      func(record *SpecRecord) { record.ImageDigest += "x" },
		"command":   func(record *SpecRecord) { record.Command = []string{"bash"} },
		"args":      func(record *SpecRecord) { record.Args = nil },
		"env の暗号文":  func(record *SpecRecord) { record.Env[1].Ciphertext = "cipher-2" },
		"files":     func(record *SpecRecord) { record.Files[0].Path = "/b" },
		"ports":     func(record *SpecRecord) { record.Ports[0].Port = 81 },
		"CPU":       func(record *SpecRecord) { record.CPUMillis++ },
		"メモリ":       func(record *SpecRecord) { record.MemoryMiB++ },
		"一時的なディスク":  func(record *SpecRecord) { record.EphemeralStorageMiB++ },
		"止める猶予":     func(record *SpecRecord) { record.StopGraceSeconds++ },
		"デプロイの待ち時間": func(record *SpecRecord) { record.DeployTimeoutSeconds++ },
		"作った時刻":     func(record *SpecRecord) { record.CreatedAt = record.CreatedAt.Add(time.Microsecond) },
	}
	covered := 0
	for name, mutate := range mutations {
		test.Run(name+"が違えば変わる", func(test *testing.T) {
			record := fingerprintRecord()
			mutate(&record)
			if record.Fingerprint(1) == got {
				test.Error("項目が違えば指紋も違うはずです")
			}
		})
		covered++
	}
	// 項目を足したのに、指紋に入れ忘れる(上の変え方を足し忘れる)ことを防ぐ
	if fields := reflect.TypeFor[SpecRecord]().NumField(); covered != fields {
		test.Errorf("SpecRecord の項目は %d 個なのに、変えて確かめたのは %d 個です", fields, covered)
	}
}
