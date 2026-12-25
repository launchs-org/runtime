package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/service"
	"github.com/launchs-org/shared/telemetry"
	"github.com/launchs-org/watcher/config"
)

// fakeIdentifier は、決めた ID かエラーを返す、クラスタの ID の取得の偽物。
type fakeIdentifier struct {
	uid string
	err error
}

func (fake fakeIdentifier) ClusterUID(context.Context) (string, error) {
	return fake.uid, fake.err
}

// fakeVerifier は、受け取った ID を記録し、決めたエラーを返す、DB の記録との照合の偽物。
type fakeVerifier struct {
	err      error
	received *string
}

func (fake fakeVerifier) Verify(_ context.Context, actualUID string) error {
	*fake.received = actualUID
	return fake.err
}

// TestVerifyCluster_Result は、ヘルスチェックと起動時の確認の結果(成功か失敗か)が、
// クラスタの ID と DB の記録の照合で決まることを確かめる。
func TestVerifyCluster_Result(test *testing.T) {
	cases := []struct {
		name       string
		identifier fakeIdentifier
		verifyErr  error
		wantErr    error
		wantUID    string
	}{
		{name: "ID が合えば成功する", identifier: fakeIdentifier{uid: "uid-a"}, wantUID: "uid-a"},
		{name: "ID が違えば ErrClusterMismatch で失敗する", identifier: fakeIdentifier{uid: "uid-b"}, verifyErr: model.ErrClusterMismatch, wantErr: model.ErrClusterMismatch, wantUID: "uid-b"},
		{name: "ID が取れなければ失敗し、照合はしない", identifier: fakeIdentifier{err: errors.New("接続できない")}, wantErr: errTestAny},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			received := ""
			err := verifyCluster(test.Context(), testCase.identifier, fakeVerifier{err: testCase.verifyErr, received: &received})
			if testCase.wantErr == nil && err != nil {
				test.Fatalf("成功のはずが %v でした", err)
			}
			if testCase.wantErr != nil && err == nil {
				test.Fatal("失敗のはずが成功しました")
			}
			if testCase.wantErr != nil && !errors.Is(testCase.wantErr, errTestAny) && !errors.Is(err, testCase.wantErr) {
				test.Fatalf("%v のはずが %v でした", testCase.wantErr, err)
			}
			if received != testCase.wantUID {
				test.Fatalf("照合に渡した ID が %q のはずが %q でした", testCase.wantUID, received)
			}
		})
	}
}

// errTestAny は、エラーの種類は問わず、失敗することだけを確かめるケースの印。
var errTestAny = errors.New("どれでもよい")

// TestIsHealthcheck_Args は、healthcheck の引数のときだけ true になることを確かめる。
func TestIsHealthcheck_Args(test *testing.T) {
	if !isHealthcheck([]string{"healthcheck"}) || isHealthcheck(nil) || isHealthcheck([]string{"other"}) {
		test.Fatal("healthcheck の引数だけが true のはずです")
	}
}

// TestHealthcheck_WithoutTelemetry は、ヘルスチェックのときだけ、監視のデータを送らない設定になることを確かめる。
// ヘルスチェックのプロセスが、動いているリーダーと同じ名前で gauge の 0 を送り、値を乱さないため。
func TestHealthcheck_WithoutTelemetry(test *testing.T) {
	cases := []struct {
		name        string
		args        []string
		wantEnabled bool
	}{
		{"healthcheck のときは送らない", []string{"healthcheck"}, false},
		{"通常の起動(引数なし)は送る", nil, true},
		{"知らない引数のときは、通常の起動として送る", []string{"other"}, true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			cfg := config.Config{Telemetry: telemetry.Config{OTLPEnabled: true}}
			got := withoutTelemetryForHealthcheck(testCase.args, cfg)
			if got.Telemetry.OTLPEnabled != testCase.wantEnabled {
				test.Errorf("OTLPEnabled が %v のはずが %v でした", testCase.wantEnabled, got.Telemetry.OTLPEnabled)
			}
		})
	}
}

// blockedIdentifier は、取り消されるまで返らない、クラスタの ID の取得の偽物。
type blockedIdentifier struct{}

func (blockedIdentifier) ClusterUID(ctx context.Context) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

// TestApplication_Lead は、片方の仕事が失敗したら、もう片方を止め、止めたことではなく、本当の失敗を返すことを確かめる。
func TestApplication_Lead(test *testing.T) {
	received := ""
	failing := service.NewLoop("test", fakeIdentifier{uid: "uid"}, fakeVerifier{err: model.ErrClusterMismatch, received: &received}, nil, time.Hour)
	blocked := service.NewLoop("test", blockedIdentifier{}, fakeVerifier{received: &received}, nil, time.Hour)
	for _, app := range []*application{{loop: failing, usageLoop: blocked}, {loop: blocked, usageLoop: failing}} {
		if err := app.lead(test.Context()); !errors.Is(err, model.ErrClusterMismatch) || errors.Is(err, context.Canceled) {
			test.Errorf("ErrClusterMismatch だけのはずが %v でした", err)
		}
	}
}
