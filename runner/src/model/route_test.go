package model

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

const (
	testRouteWorkload  = "01997a3e-0000-7000-8000-000000000001"
	otherRouteWorkload = "01997a3e-0000-7000-8000-000000000002"
)

// TestRoute_Address は、host と path の決まりを確かめる。
func TestRoute_Address(test *testing.T) {
	label := strings.Repeat("a", 63)
	cases := []struct {
		name, host, path string
		field            string // 空なら受け付ける
		wantHost         string
		wantPath         string
	}{
		{"そのまま", "api.example.com", "/", "", "api.example.com", "/"},
		{"大文字の host は小文字にする", "API.Example.com", "/", "", "api.example.com", "/"},
		{"path の大文字は残し、末尾の / は取る", "a.example.com", "/Api/v1/", "", "a.example.com", "/Api/v1"},
		{"長さの上限の部分", label + ".example.com", "/", "", label + ".example.com", "/"},
		{"数字で始まる host", "1.example.com", "/", "", "1.example.com", "/"},
		{"点を含む部分", "a.example.com", "/.well-known/x", "", "a.example.com", "/.well-known/x"},
		{"長さの上限の path", "a.example.com", "/" + strings.Repeat("a", 1023), "", "a.example.com", "/" + strings.Repeat("a", 1023)},
		{"空の host", "", "/", "host", "", ""},
		{"1つの部分だけの host", "localhost", "/", "host", "", ""},
		{"IP アドレス", "192.0.2.1", "/", "host", "", ""},
		{"ワイルドカード", "*.example.com", "/", "host", "", ""},
		{"ポート番号", "a.example.com:80", "/", "host", "", ""},
		{"末尾の点", "a.example.com.", "/", "host", "", ""},
		{"ハイフンで始まる部分", "-a.example.com", "/", "host", "", ""},
		{"長すぎる部分", label + "a.example.com", "/", "host", "", ""},
		{"長すぎる host", strings.Repeat("a.", 126) + "com", "/", "host", "", ""},
		{"host のバッククォート", "a`.example.com", "/", "host", "", ""},
		{"host の改行", "a.example.com\n", "/", "host", "", ""},
		{"空の path", "a.example.com", "", "path", "", ""},
		{"/ で始まらない", "a.example.com", "api", "path", "", ""},
		{"ルールの注入", "a.example.com", "/`) || Host(`victim.example.com", "path", "", ""},
		{"path の改行", "a.example.com", "/a\n", "path", "", ""},
		{"親への参照", "a.example.com", "/a/../b", "path", "", ""},
		{"末尾の親への参照", "a.example.com", "/a/..", "path", "", ""},
		{"今の場所", "a.example.com", "/./a", "path", "", ""},
		{"空の部分", "a.example.com", "/a//b", "path", "", ""},
		{"/ が2つだけ", "a.example.com", "//", "path", "", ""},
		{"問い合わせ", "a.example.com", "/a?b", "path", "", ""},
		{"符号化", "a.example.com", "/%2e%2e", "path", "", ""},
		{"長すぎる path", "a.example.com", "/" + strings.Repeat("a", 1024), "path", "", ""},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			route, err := NewRoute("r", "t", RouteInput{Host: testCase.host, Path: testCase.path, WorkloadID: testRouteWorkload, Port: "web"}, time.Now())
			if testCase.field == "" {
				if err != nil || route.Record().Host != testCase.wantHost || route.Record().Path != testCase.wantPath {
					test.Fatalf("%s %s のはずが %+v、%v でした", testCase.wantHost, testCase.wantPath, route.Record(), err)
				}
				return
			}
			var invalid *rule.InputError
			if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Field != testCase.field {
				test.Fatalf("%s だけの誤りのはずが %v でした", testCase.field, err)
			}
		})
	}
}

// TestRoute_InputProblems は、誤りをまとめて返すことと、ID の読み方を確かめる。
func TestRoute_InputProblems(test *testing.T) {
	_, err := NewRoute("r", "t", RouteInput{}, time.Now())
	var invalid *rule.InputError
	if !errors.As(err, &invalid) || len(invalid.Problems) != 4 {
		test.Errorf("4件の誤りのはずが %v でした", err)
	}
	id, err := NewRouteID()
	if err != nil {
		test.Fatal(err)
	}
	if parsed, err := ParseRouteID(strings.ToUpper(id.String())); err != nil || parsed != id {
		test.Errorf("%s のはずが %s、%v でした", id, parsed, err)
	}
	if _, err := ParseRouteID("x"); !errors.Is(err, ErrRouteNotFound) {
		test.Errorf("ErrRouteNotFound のはずが %v でした", err)
	}
}

// TestRoute_Status は、状態の決め方を確かめる。付け替えた後を見るまでは ready にしない。
func TestRoute_Status(test *testing.T) {
	ready, creating, now := "ready", "creating", time.Now()
	old, current := int64(1), int64(2)
	cases := []struct {
		name   string
		record RouteRecord
		want   RouteStatus
	}{
		{"まだ見ていない", RouteRecord{Generation: 2}, RouteCreating},
		{"今の世代を見た", RouteRecord{Generation: 2, Status: &ready, ObservedGeneration: &current}, RouteReady},
		{"古い世代しか見ていない", RouteRecord{Generation: 2, Status: &ready, ObservedGeneration: &old}, RouteCreating},
		{"見たが、できていない", RouteRecord{Generation: 2, Status: &creating, ObservedGeneration: &current}, RouteCreating},
		{"削除中", RouteRecord{Generation: 2, Status: &ready, ObservedGeneration: &current, DeleteRequestedAt: &now}, RouteDeleting},
		{"Tenant が削除中", RouteRecord{Generation: 2, Status: &ready, ObservedGeneration: &current, TenantDeleting: true}, RouteDeleting},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := RestoreRoute(testCase.record).Status(); got != testCase.want {
				test.Errorf("%s のはずが %s でした", testCase.want, got)
			}
		})
	}
}

// TestRoute_Retarget は、付け替えで世代が進むこと、同じ向け先なら何も変わらないこと、断る場合を確かめる。
func TestRoute_Retarget(test *testing.T) {
	now := time.Unix(100, 0)
	same, other, port, bad := testRouteWorkload, otherRouteWorkload, "admin", "Bad Port"
	cases := []struct {
		name           string
		change         RouteChange
		deleting       bool
		tenantDeleting bool
		generation     int64
		failure        error // nil でも invalid なら入力の誤り
		invalid        bool
	}{
		{name: "向け先", change: RouteChange{WorkloadID: &other}, generation: 2},
		{name: "ポート", change: RouteChange{Port: &port}, generation: 2},
		{name: "同じ向け先", change: RouteChange{WorkloadID: &same}, generation: 1},
		{name: "何も無い", invalid: true},
		{name: "ID でない", change: RouteChange{WorkloadID: &bad}, invalid: true},
		{name: "ポートの形", change: RouteChange{Port: &bad}, invalid: true},
		{name: "削除中", change: RouteChange{Port: &port}, deleting: true, failure: ErrRouteDeleting},
		{name: "Tenant が削除中", change: RouteChange{Port: &port}, tenantDeleting: true, failure: rule.ErrTenantDeleting},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			route := RestoreRoute(RouteRecord{WorkloadID: testRouteWorkload, Port: "web", Generation: 1, TenantDeleting: testCase.tenantDeleting})
			if testCase.deleting {
				route.RequestDelete(now)
			}
			before := route.Record()
			err := route.Retarget(testCase.change, now)
			var invalid *rule.InputError
			if errors.As(err, &invalid) != testCase.invalid || (!testCase.invalid && !errors.Is(err, testCase.failure)) {
				test.Fatalf("%v(入力の誤り %v)のはずが %v でした", testCase.failure, testCase.invalid, err)
			}
			if err != nil {
				if route.Record() != before {
					test.Errorf("断ったときは変わらないはずが %+v でした", route.Record())
				}
				return
			}
			if route.Record().Generation != testCase.generation || (testCase.generation == 1) != (route.Record() == before) {
				test.Errorf("世代は %d のはずが %+v でした", testCase.generation, route.Record())
			}
		})
	}
}

// TestRoute_RequestDelete は、もう一度の削除で、最初の時刻が残ることを確かめる。
func TestRoute_RequestDelete(test *testing.T) {
	route := RestoreRoute(RouteRecord{})
	route.RequestDelete(time.Unix(1, 0))
	route.RequestDelete(time.Unix(2, 0))
	if got := route.Record().DeleteRequestedAt; got == nil || got.Unix() != 1 {
		test.Errorf("最初の時刻のはずが %v でした", got)
	}
}

// TestRouteTarget_Accept は、向けられる相手を確かめる。
func TestRouteTarget_Accept(test *testing.T) {
	ports := []PortRecord{{Name: "web", Port: 80, Protocol: "http"}, {Name: "db", Port: 81, Protocol: "tcp"}}
	cases := []struct {
		name    string
		target  RouteTarget
		port    string
		failure error
		invalid bool
	}{
		{name: "http のポート", target: RouteTarget{Type: sharedmodel.WorkloadTypeLongRunning, Ports: ports}, port: "web"},
		{name: "tcp のポート", target: RouteTarget{Type: sharedmodel.WorkloadTypeLongRunning, Ports: ports}, port: "db", invalid: true},
		{name: "無いポート", target: RouteTarget{Type: sharedmodel.WorkloadTypeLongRunning, Ports: ports}, port: "x", invalid: true},
		{name: "job", target: RouteTarget{Type: sharedmodel.WorkloadTypeJob, Ports: ports}, port: "web", failure: ErrRouteTargetIsJob},
		{name: "削除中", target: RouteTarget{Type: sharedmodel.WorkloadTypeLongRunning, Deleting: true, Ports: ports}, port: "web", failure: ErrWorkloadDeleting},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			err := testCase.target.Accept(testCase.port)
			var invalid *rule.InputError
			if errors.As(err, &invalid) != testCase.invalid || (!testCase.invalid && !errors.Is(err, testCase.failure)) {
				test.Errorf("%v(入力の誤り %v)のはずが %v でした", testCase.failure, testCase.invalid, err)
			}
		})
	}
	if err := CheckRoutedPorts([]string{"web"}, ports); err != nil {
		test.Errorf("ポートが残っていれば通るはずが %v でした", err)
	}
	if err := CheckRoutedPorts([]string{"web", "db"}, ports); !errors.Is(err, ErrPortUsedByRoute) {
		test.Errorf("http でなくなったら ErrPortUsedByRoute のはずが %v でした", err)
	}
}
