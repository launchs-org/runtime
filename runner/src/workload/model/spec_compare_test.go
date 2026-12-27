package model

import (
	"bytes"
	"encoding/base64"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"

	"github.com/launchs-org/runner/base/auth"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// compareDigest は、比べるテストで使う、固定した digest。
const compareDigest = rule.ImageDigest("docker.io/library/nginx@sha256:aaa")

// publishedSpec は、入力を確かめて、版と digest を決めた Spec を作る。
func publishedSpec(test *testing.T, input SpecInput, digest rule.ImageDigest) Spec {
	test.Helper()
	spec, err := NewSpec("", input, testLimits())
	if err != nil {
		test.Fatal(err)
	}
	return spec.Publish(1, digest, testNow())
}

// richSpecInput は、比べる項目をすべて持つ入力。
func richSpecInput() SpecInput {
	return SpecInput{
		Image: "nginx:1.27", Command: []string{"sh", "-c"}, Args: []string{"a", "b"},
		Env:   []EnvInput{{Name: "PLAIN", Value: plain("v1")}, {Name: "TOKEN", Value: plain("s3cr3t"), Secret: true}},
		Files: []FileInput{{Path: "/etc/a", Content: plain("A")}, {Path: "/etc/key", Content: plain("K"), Secret: true}},
		Ports: []PortInput{{Name: "http", Port: 80, Protocol: "http"}, {Name: "dns", Port: 53, Protocol: "udp"}},
	}
}

// TestSpec_SameContent は、同じ中身か違う中身かの判断(dev-docs/testing.md の「Spec の比較」)を確かめる。
func TestSpec_SameContent(test *testing.T) {
	cases := []struct {
		name   string
		mutate func(input *SpecInput)
		digest rule.ImageDigest // 空なら同じ digest
		same   bool
	}{
		{"全く同じ", func(*SpecInput) {}, "", true},
		{"env の並び順だけが違う", func(input *SpecInput) { input.Env[0], input.Env[1] = input.Env[1], input.Env[0] }, "", true},
		{"files の並び順だけが違う", func(input *SpecInput) { input.Files[0], input.Files[1] = input.Files[1], input.Files[0] }, "", true},
		{"ports の並び順だけが違う", func(input *SpecInput) { input.Ports[0], input.Ports[1] = input.Ports[1], input.Ports[0] }, "", true},
		{"command の順番が違う", func(input *SpecInput) { input.Command = []string{"-c", "sh"} }, "", false},
		{"args の順番が違う", func(input *SpecInput) { input.Args = []string{"b", "a"} }, "", false},
		{"digest が違う(タグは同じ)", func(*SpecInput) {}, "docker.io/library/nginx@sha256:bbb", false},
		{"タグの書き方だけが違い、digest は同じ", func(input *SpecInput) { input.Image = "nginx:latest" }, "", true},
		{"秘密の env の値が違う", func(input *SpecInput) { input.Env[1].Value = plain("other") }, "", false},
		{"秘密のファイルの中身が違う", func(input *SpecInput) { input.Files[1].Content = plain("other") }, "", false},
		{"秘密でない env の値が違う", func(input *SpecInput) { input.Env[0].Value = plain("v2") }, "", false},
		{"値は同じで、secret の印だけが違う env", func(input *SpecInput) { input.Env[0].Secret = true }, "", false},
		{"値は同じで、secret の印だけが違うファイル", func(input *SpecInput) { input.Files[1].Secret = false }, "", false},
		{"env の name が違う", func(input *SpecInput) { input.Env[0].Name = "OTHER" }, "", false},
		{"env が1つ多い", func(input *SpecInput) { input.Env = append(input.Env, EnvInput{Name: "X", Value: plain("x")}) }, "", false},
		{"files が1つ少ない", func(input *SpecInput) { input.Files = input.Files[:1] }, "", false},
		{"ポートの番号が違う", func(input *SpecInput) { input.Ports[0].Port = 8080 }, "", false},
		{"ポートの protocol が違う", func(input *SpecInput) { input.Ports[0].Protocol = "tcp" }, "", false},
		{"ポートの name が違う", func(input *SpecInput) { input.Ports[0].Name = "web" }, "", false},
		{"資源が違う", func(input *SpecInput) { input.Resources.MemoryMiB = intPtr(512) }, "", false},
		{"止めるときの猶予が違う", func(input *SpecInput) { input.StopGraceSeconds = intPtr(10) }, "", false},
		{"反映を待つ時間が違う", func(input *SpecInput) { input.DeployTimeoutSeconds = intPtr(600) }, "", false},
		{"既定値を明示しても、省いたのと同じ", func(input *SpecInput) {
			input.StopGraceSeconds, input.DeployTimeoutSeconds = intPtr(DefaultStopGraceSeconds), intPtr(defaultDeployTimeoutSeconds)
			input.Resources = ResourcesInput{CPUMillis: intPtr(defaultCPUMillis), MemoryMiB: intPtr(defaultMemoryMiB), EphemeralStorageMiB: intPtr(defaultEphemeralStorageMiB)}
		}, "", true},
		{"command を省くと、ある場合と違う", func(input *SpecInput) { input.Command = nil }, "", false},
	}
	base := publishedSpec(test, richSpecInput(), compareDigest)
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			input := richSpecInput()
			testCase.mutate(&input)
			digest := compareDigest
			if testCase.digest != "" {
				digest = testCase.digest
			}
			other := publishedSpec(test, input, digest)
			if got := base.SameContent(other); got != testCase.same {
				test.Errorf("同じかは %v のはずが %v でした", testCase.same, got)
			}
			if got := other.SameContent(base); got != testCase.same {
				test.Errorf("逆から比べても %v のはずが %v でした", testCase.same, got)
			}
		})
	}
}

// TestSpec_SameContentOmitted は、command と args を省いたものと、空の配列を送ったものが同じことを確かめる。
func TestSpec_SameContentOmitted(test *testing.T) {
	omitted := publishedSpec(test, SpecInput{Image: "nginx"}, compareDigest)
	empty := publishedSpec(test, SpecInput{Image: "nginx", Command: []string{}, Args: []string{}, Env: []EnvInput{}, Ports: []PortInput{}}, compareDigest)
	if !omitted.SameContent(empty) {
		test.Error("省いたものと空の配列は同じはずです")
	}
}

// openerCipher は、テストに使う、決まった鍵の Cipher を作る(本番の鍵ではない)。
func openerCipher(test *testing.T, fill byte) *secret.Cipher {
	test.Helper()
	cipher, err := secret.NewCipher(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, 32)))
	if err != nil {
		test.Fatal(err)
	}
	return cipher
}

// TestSpec_RestoreWithSecrets は、暗号化して保存した Spec を復号して戻すと、元の中身と同じになることと、
// 復号できないときに値が出ないことを確かめる。
func TestSpec_RestoreWithSecrets(test *testing.T) {
	cipher := openerCipher(test, 1)
	original := publishedSpec(test, richSpecInput(), compareDigest)
	record, err := original.Record("wl-1", cipher.Seal)
	if err != nil {
		test.Fatal(err)
	}
	test.Run("復号して戻した Spec は、元の中身と同じ", func(test *testing.T) {
		restored, err := RestoreSpecWithSecrets(record, cipher.Open)
		if err != nil || !restored.SameContent(original) {
			test.Errorf("同じ中身のはずが %v でした", err)
		}
	})
	test.Run("暗号文の無い RestoreSpec は、秘密の値が空なので、元と違う中身になる", func(test *testing.T) {
		if RestoreSpec(record).SameContent(original) {
			test.Error("復号していない Spec は、秘密の値を持たないので違うはずです")
		}
	})
	cases := []struct {
		name   string
		cipher *secret.Cipher
		mutate func(record *SpecRecord)
	}{
		{"別の鍵で暗号化されている", openerCipher(test, 2), func(*SpecRecord) {}},
		{"暗号文が置かれた版と、行の版が違う", cipher, func(record *SpecRecord) { record.Version = 2 }},
		{"暗号文が別の Workload のもの", cipher, func(record *SpecRecord) { record.WorkloadID = "wl-2" }},
	}
	for _, testCase := range cases {
		test.Run(testCase.name+"と、復号に失敗し、値は出ない", func(test *testing.T) {
			mutated := record
			testCase.mutate(&mutated)
			_, err := RestoreSpecWithSecrets(mutated, testCase.cipher.Open)
			if !errors.Is(err, secret.ErrDecrypt) && !errors.Is(err, secret.ErrUnknownKey) {
				test.Fatalf("復号の失敗のはずが %v でした", err)
			}
			if strings.Contains(err.Error(), "s3cr3t") {
				test.Errorf("エラーの文に値が出ています: %v", err)
			}
		})
	}
}

// TestSpec_SameNonSecret は、秘密の値を除いた比較が、秘密の値の中身だけを無視し、他の違いは見逃さないことを確かめる。
func TestSpec_SameNonSecret(test *testing.T) {
	base := publishedSpec(test, richSpecInput(), compareDigest)
	cases := []struct {
		name   string
		mutate func(input *SpecInput)
		same   bool
	}{
		{"秘密の env の値だけが違う", func(input *SpecInput) { input.Env[1].Value = plain("other") }, true},
		{"秘密のファイルの中身だけが違う", func(input *SpecInput) { input.Files[1].Content = plain("other") }, true},
		{"秘密でない env の値が違う", func(input *SpecInput) { input.Env[0].Value = plain("v2") }, false},
		{"秘密でないファイルの中身が違う", func(input *SpecInput) { input.Files[0].Content = plain("B") }, false},
		{"secret の印が違う", func(input *SpecInput) { input.Env[0].Secret = true }, false},
		{"ポートが違う", func(input *SpecInput) { input.Ports[0].Port = 81 }, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			input := richSpecInput()
			testCase.mutate(&input)
			if got := base.SameNonSecret(publishedSpec(test, input, compareDigest)); got != testCase.same {
				test.Errorf("同じかは %v のはずが %v でした", testCase.same, got)
			}
		})
	}
}

// TestSpec_SameFilesAndPorts は、ファイルとポートの比べ方を、1つずつの違いで確かめる(env の比べ方の確認が、ここで抜けないように)。
func TestSpec_SameFilesAndPorts(test *testing.T) {
	file := func(path, content string, isSecret bool) File {
		return File{path: path, content: secret.NewValue(content), secret: isSecret}
	}
	test.Run("ファイルは path だけが違えば違う", func(test *testing.T) {
		if sameFiles([]File{file("/a", "x", false)}, []File{file("/b", "x", false)}, true) {
			test.Error("path が違えば違うはずです")
		}
	})
	test.Run("ファイルは秘密でない中身だけが違えば違う(secrets を比べなくても)", func(test *testing.T) {
		if sameFiles([]File{file("/a", "x", false)}, []File{file("/a", "y", false)}, false) {
			test.Error("秘密でない中身が違えば違うはずです")
		}
	})
	test.Run("ファイルは秘密の中身だけが違えば、secrets を比べるときだけ違う", func(test *testing.T) {
		left, right := []File{file("/a", "x", true)}, []File{file("/a", "y", true)}
		if sameFiles(left, right, true) || !sameFiles(left, right, false) {
			test.Error("秘密の中身は secrets を比べるときだけ見るはずです")
		}
	})
	port := func(name string, number int) Port { return Port{name: Name(name), number: number, protocol: "http"} }
	test.Run("ポートが1つ増えれば違う", func(test *testing.T) {
		if samePorts([]Port{port("a", 1)}, []Port{port("a", 1), port("b", 2)}) {
			test.Error("ポートが増えれば違うはずです")
		}
	})
	test.Run("同じ数でも、1つが別のポートなら違う", func(test *testing.T) {
		if samePorts([]Port{port("a", 1), port("b", 2)}, []Port{port("a", 1), port("c", 2)}) {
			test.Error("name が違えば違うはずです")
		}
	})
}

// TestSpec_EveryFieldIsCompared は、Spec の項目を足したのに、比較に入れ忘れることを防ぐ。
// すべての項目を1つずつ変えて、比較に効くか(効かないと決めたものだけが同じ)を確かめ、項目の数が表と合うかも見る。
func TestSpec_EveryFieldIsCompared(test *testing.T) {
	base := publishedSpec(test, richSpecInput(), compareDigest)
	cases := map[string]struct {
		mutate func(spec *Spec)
		same   bool // 比べない項目なら true
	}{
		"version": {func(spec *Spec) { spec.version = 9 }, true},
		"image":   {func(spec *Spec) { spec.image = "other:1" }, true},
		"digest":  {func(spec *Spec) { spec.digest = "docker.io/library/nginx@sha256:zzz" }, false},
		"command": {func(spec *Spec) { spec.command = []string{"other"} }, false},
		"args":    {func(spec *Spec) { spec.args = []string{"other"} }, false},
		"env":     {func(spec *Spec) { spec.env = spec.env[:1] }, false},
		"files":   {func(spec *Spec) { spec.files = spec.files[:1] }, false},
		"api_permissions": {func(spec *Spec) {
			spec.permissions = auth.RestorePermissions([]sharedmodel.PermissionRecord{{Action: "workload.read", Workload: "*"}})
		}, false},
		"pullAuth":  {func(spec *Spec) { spec.pullAuth = &rule.RegistryAuth{Username: "other"} }, false},
		"mounts":    {func(spec *Spec) { spec.mounts = []Mount{{volume: "data", path: "/data"}} }, false},
		"ports":     {func(spec *Spec) { spec.ports = spec.ports[:1] }, false},
		"resources": {func(spec *Spec) { spec.resources.CPUMillis++ }, false},
		"healthCheck": {func(spec *Spec) {
			spec.healthCheck = HealthCheck{liveness: &Probe{record: sharedmodel.ProbeRecord{Type: "tcp", Port: "http", PeriodSeconds: 10, TimeoutSeconds: 1, FailureThreshold: 3}}}
		}, false},
		"stopGraceSeconds":     {func(spec *Spec) { spec.stopGraceSeconds++ }, false},
		"deployTimeoutSeconds": {func(spec *Spec) { spec.deployTimeoutSeconds++ }, false},
		// job だけの項目。job はデプロイできないので、比べることが無い
		"retries":        {func(spec *Spec) { spec.retries = new(int) }, true},
		"timeoutSeconds": {func(spec *Spec) { spec.timeoutSeconds = new(int) }, true},
		"profile":        {func(spec *Spec) { spec.profile = sharedmodel.ProfileRootlessBuild }, true},
		"createdAt":      {func(spec *Spec) { spec.createdAt = spec.createdAt.Add(time.Hour) }, true},
	}
	if fields := reflect.TypeFor[Spec]().NumField(); len(cases) != fields {
		test.Fatalf("Spec の項目は %d 個なのに、表は %d 個です。足した項目を比べるか、比べないと決めて表に足してください", fields, len(cases))
	}
	for name, testCase := range cases {
		test.Run(name, func(test *testing.T) {
			changed := base
			testCase.mutate(&changed)
			if got := base.SameContent(changed); got != testCase.same {
				test.Errorf("%s を変えたときの「同じ」は %v のはずが %v でした", name, testCase.same, got)
			}
		})
	}
}
