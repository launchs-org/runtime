package model

import (
	"strings"
	"testing"

	sharedmodel "github.com/launchs-org/shared/model"
)

// healthInput は、ポートが web(http の 80)と dns(udp の 53)の Spec に、ヘルスチェックを付けた入力。
func healthInput(health *HealthCheckInput) SpecInput {
	return SpecInput{
		Image: "nginx:1.27", HealthCheck: health,
		Ports: []PortInput{{Name: "web", Port: 80, Protocol: "http"}, {Name: "dns", Port: 53, Protocol: "udp"}},
	}
}

// TestNewSpec_HealthCheck は、ヘルスチェックの値の決まり(種類ごとの必須と余分、無いポート、udp のポート、範囲の端)を確かめる。
func TestNewSpec_HealthCheck(test *testing.T) {
	cases := []struct {
		name  string
		input *HealthCheckInput
		field string // 空なら通る
	}{
		{"null は省略と同じ", nil, ""},
		{"空のオブジェクトは省略と同じ", &HealthCheckInput{}, ""},
		{"http に port と path があれば通る", &HealthCheckInput{Readiness: &ProbeInput{Type: "http", Port: "web", Path: "/healthz"}}, ""},
		{"tcp に port があれば通る", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web"}}, ""},
		{"command にコマンドがあれば通る", &HealthCheckInput{Liveness: &ProbeInput{Type: "command", Command: []string{"true"}}}, ""},
		{"知らない種類は断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "grpc"}}, "health_check.readiness.type"},
		{"種類が空なら断る", &HealthCheckInput{Readiness: &ProbeInput{}}, "health_check.readiness.type"},
		{"http に port が無ければ断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "http", Path: "/"}}, "health_check.readiness.port"},
		{"http に path が無ければ断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "http", Port: "web"}}, "health_check.readiness.path"},
		{"path が / で始まらなければ断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "http", Port: "web", Path: "healthz"}}, "health_check.readiness.path"},
		{"path が 2048 バイトなら通る", &HealthCheckInput{Readiness: &ProbeInput{Type: "http", Port: "web", Path: "/" + strings.Repeat("a", 2047)}}, ""},
		{"path が 2049 バイトなら断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "http", Port: "web", Path: "/" + strings.Repeat("a", 2048)}}, "health_check.readiness.path"},
		{"path に制御文字(改行)があれば断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "http", Port: "web", Path: "/a\n"}}, "health_check.readiness.path"},
		{"path に DEL があれば断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "http", Port: "web", Path: "/a\x7f"}}, "health_check.readiness.path"},
		{"path に空白があれば断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "http", Port: "web", Path: "/a b"}}, "health_check.readiness.path"},
		{"path に # があれば断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "http", Port: "web", Path: "/a#b"}}, "health_check.readiness.path"},
		{"path が // で始まれば断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "http", Port: "web", Path: "//healthz"}}, "health_check.readiness.path"},
		{"path に NUL があれば断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "http", Port: "web", Path: "/a\x00"}}, "health_check.readiness.path"},
		{"http に command があれば断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "http", Port: "web", Path: "/", Command: []string{"x"}}}, "health_check.readiness.command"},
		{"tcp に path があれば断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "tcp", Port: "web", Path: "/"}}, "health_check.readiness.path"},
		{"tcp に port が無ければ断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "tcp"}}, "health_check.readiness.port"},
		{"command にコマンドが無ければ断る", &HealthCheckInput{Liveness: &ProbeInput{Type: "command"}}, "health_check.liveness.command"},
		{"command に port があれば断る", &HealthCheckInput{Liveness: &ProbeInput{Type: "command", Command: []string{"x"}, Port: "web"}}, "health_check.liveness.port"},
		{"command に path があれば断る", &HealthCheckInput{Liveness: &ProbeInput{Type: "command", Command: []string{"x"}, Path: "/"}}, "health_check.liveness.path"},
		{"command の項目に NUL があれば断る", &HealthCheckInput{Liveness: &ProbeInput{Type: "command", Command: []string{"a\x00"}}}, "health_check.liveness.command[0]"},
		{"ポートの name が無ければ断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "tcp", Port: "none"}}, "health_check.readiness.port"},
		{"udp のポートは断る", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "dns"}}, "health_check.liveness.port"},
		{"initial_delay_seconds が 0 なら通る", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web", InitialDelaySeconds: intPtr(0)}}, ""},
		{"initial_delay_seconds が 3600 なら通る", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web", InitialDelaySeconds: intPtr(3600)}}, ""},
		{"initial_delay_seconds が 3601 なら断る", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web", InitialDelaySeconds: intPtr(3601)}}, "health_check.liveness.initial_delay_seconds"},
		{"initial_delay_seconds が負なら断る", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web", InitialDelaySeconds: intPtr(-1)}}, "health_check.liveness.initial_delay_seconds"},
		{"period_seconds が 1 なら通る", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web", PeriodSeconds: intPtr(1)}}, ""},
		{"period_seconds が 0 なら断る", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web", PeriodSeconds: intPtr(0)}}, "health_check.liveness.period_seconds"},
		{"period_seconds が 3601 なら断る", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web", PeriodSeconds: intPtr(3601)}}, "health_check.liveness.period_seconds"},
		{"timeout_seconds が 0 なら断る", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web", TimeoutSeconds: intPtr(0)}}, "health_check.liveness.timeout_seconds"},
		{"timeout_seconds が 3600 なら通る", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web", TimeoutSeconds: intPtr(3600)}}, ""},
		{"failure_threshold が 1000 なら通る", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web", FailureThreshold: intPtr(1000)}}, ""},
		{"failure_threshold が 1001 なら断る", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web", FailureThreshold: intPtr(1001)}}, "health_check.liveness.failure_threshold"},
		{"failure_threshold が 0 なら断る", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web", FailureThreshold: intPtr(0)}}, "health_check.liveness.failure_threshold"},
		{"readiness の猶予 + 10 が deploy_timeout_seconds(既定 300)未満なら通る", &HealthCheckInput{Readiness: &ProbeInput{Type: "tcp", Port: "web", InitialDelaySeconds: intPtr(289)}}, ""},
		{"readiness の猶予 + 10 が deploy_timeout_seconds ちょうどなら断る", &HealthCheckInput{Readiness: &ProbeInput{Type: "tcp", Port: "web", InitialDelaySeconds: intPtr(290)}}, "health_check.readiness.initial_delay_seconds"},
		{"liveness の猶予は deploy_timeout_seconds と比べない", &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web", InitialDelaySeconds: intPtr(3000)}}, ""},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			_, err := NewSpec("spec", healthInput(testCase.input), testLimits())
			if testCase.field == "" {
				if err != nil {
					test.Errorf("通るはずが %v でした", err)
				}
				return
			}
			if !hasField(problemFields(err), "spec."+testCase.field) {
				test.Errorf("spec.%s が断られるはずが %v でした", testCase.field, problemFields(err))
			}
		})
	}
}

// TestNewSpec_HealthCheckDefaults は、確認の数の項目を省くと既定値が入り、省いた確認は省いたままになることを確かめる。
func TestNewSpec_HealthCheckDefaults(test *testing.T) {
	spec, err := NewSpec("", healthInput(&HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web"}}), testLimits())
	if err != nil {
		test.Fatal(err)
	}
	probe := spec.HealthCheck().Liveness()
	if probe == nil || probe.InitialDelaySeconds() != 0 || probe.PeriodSeconds() != 10 || probe.TimeoutSeconds() != 1 || probe.FailureThreshold() != 3 {
		test.Errorf("既定値(0、10、1、3)が入るはずが %+v でした", probe)
	}
	if spec.HealthCheck().Readiness() != nil {
		test.Error("省いた readiness は省いたままのはずです")
	}
	empty, err := NewSpec("", healthInput(&HealthCheckInput{}), testLimits())
	if err != nil || !empty.HealthCheck().IsEmpty() || empty.HealthCheck().Record() != nil {
		test.Errorf("{} は省略と同じのはずが %v でした", err)
	}
}

// TestNewSpec_HealthCheckCommandSize は、ヘルスチェックの command が、command と args の上限(個数と大きさ)に足して数えられることを確かめる。
func TestNewSpec_HealthCheckCommandSize(test *testing.T) {
	many := make([]string, 600)
	input := healthInput(&HealthCheckInput{Liveness: &ProbeInput{Type: "command", Command: many}})
	input.Command = make([]string, 401)
	if _, err := NewSpec("", input, testLimits()); !hasField(problemFields(err), "command") {
		test.Errorf("合わせて 1001 個なら断られるはずが %v でした", err)
	}
	input.Command = make([]string, 400)
	if _, err := NewSpec("", input, testLimits()); err != nil {
		test.Errorf("合わせて 1000 個なら通るはずが %v でした", err)
	}
	big := healthInput(&HealthCheckInput{Liveness: &ProbeInput{Type: "command", Command: []string{strings.Repeat("a", 40<<10)}}})
	big.Args = []string{strings.Repeat("b", 30<<10)}
	if _, err := NewSpec("", big, testLimits()); !hasField(problemFields(err), "command") {
		test.Errorf("合わせて 64KiB を超えれば断られるはずが %v でした", err)
	}
}

// TestSpec_SameContentHealthCheck は、ヘルスチェックの比べ方(省略と明示、実際に使う確認どうし)を確かめる。
func TestSpec_SameContentHealthCheck(test *testing.T) {
	defaultReadiness := &ProbeInput{Type: "tcp", Port: "web"}
	cases := []struct {
		name  string
		left  *HealthCheckInput
		right *HealthCheckInput
		same  bool
	}{
		{"どちらも省略", nil, nil, true},
		{"null と {} は同じ", nil, &HealthCheckInput{}, true},
		{"readiness を省くと、番号が一番小さい TCP のポートへの接続を明示したものと同じ", nil, &HealthCheckInput{Readiness: defaultReadiness}, true},
		{"readiness を別のポートに向ければ違う", nil, &HealthCheckInput{Readiness: &ProbeInput{Type: "http", Port: "web", Path: "/"}}, false},
		{"数の項目の既定値を明示しても同じ", &HealthCheckInput{Readiness: defaultReadiness},
			&HealthCheckInput{Readiness: &ProbeInput{Type: "tcp", Port: "web", PeriodSeconds: intPtr(10), TimeoutSeconds: intPtr(1), FailureThreshold: intPtr(3), InitialDelaySeconds: intPtr(0)}}, true},
		{"猶予が違えば違う", &HealthCheckInput{Readiness: defaultReadiness}, &HealthCheckInput{Readiness: &ProbeInput{Type: "tcp", Port: "web", InitialDelaySeconds: intPtr(5)}}, false},
		{"liveness を足せば違う", nil, &HealthCheckInput{Liveness: &ProbeInput{Type: "tcp", Port: "web"}}, false},
		{"liveness の path が違えば違う", &HealthCheckInput{Liveness: &ProbeInput{Type: "http", Port: "web", Path: "/a"}}, &HealthCheckInput{Liveness: &ProbeInput{Type: "http", Port: "web", Path: "/b"}}, false},
		{"command の確認は順番まで比べる", &HealthCheckInput{Liveness: &ProbeInput{Type: "command", Command: []string{"a", "b"}}},
			&HealthCheckInput{Liveness: &ProbeInput{Type: "command", Command: []string{"b", "a"}}}, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			left := publishedSpec(test, healthInput(testCase.left), compareDigest)
			right := publishedSpec(test, healthInput(testCase.right), compareDigest)
			if got := left.SameContent(right); got != testCase.same || right.SameContent(left) != testCase.same {
				test.Errorf("同じかは %v のはずが %v でした", testCase.same, got)
			}
		})
	}
}

// TestSpec_HealthCheckPortOrder は、readiness を省いたとき、ポートの並び順だけが違っても同じ中身になる(最初のポートにしない)ことを確かめる。
func TestSpec_HealthCheckPortOrder(test *testing.T) {
	first := SpecInput{Image: "nginx", Ports: []PortInput{{Name: "a", Port: 90, Protocol: "tcp"}, {Name: "b", Port: 80, Protocol: "http"}}}
	second := SpecInput{Image: "nginx", Ports: []PortInput{{Name: "b", Port: 80, Protocol: "http"}, {Name: "a", Port: 90, Protocol: "tcp"}}}
	if !publishedSpec(test, first, compareDigest).SameContent(publishedSpec(test, second, compareDigest)) {
		test.Error("ポートの並び順だけが違えば、readiness を省いたものは同じはずです")
	}
}

// TestHealthCheck_Record は、DB の形と行き来しても同じ中身で、省かれたものは NULL(nil)になることを確かめる。
func TestHealthCheck_Record(test *testing.T) {
	spec := publishedSpec(test, healthInput(&HealthCheckInput{Readiness: &ProbeInput{Type: "http", Port: "web", Path: "/h"}, Liveness: &ProbeInput{Type: "command", Command: []string{"x"}}}), compareDigest)
	record := spec.HealthCheck().Record()
	if record == nil || record.Readiness == nil || record.Liveness == nil || record.Readiness.Type != sharedmodel.ProbeTypeHTTP {
		test.Fatalf("両方の確認が入るはずが %+v でした", record)
	}
	restored := restoreHealthCheck(record)
	if !sameProbe(restored.Record().Readiness, record.Readiness) || !sameProbe(restored.Record().Liveness, record.Liveness) {
		test.Error("戻しても同じはずです")
	}
	if !restoreHealthCheck(nil).IsEmpty() {
		test.Error("NULL からは空のヘルスチェックになるはずです")
	}
}
