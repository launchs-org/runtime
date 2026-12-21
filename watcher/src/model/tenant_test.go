package model

import "testing"

// stringPointer は、テストで値を指す文字列のポインターを作る。
func stringPointer(value string) *string { return &value }

// TestTenantObservation_Judge は、Kubernetes の様子から状態を判断する決まりを確かめる。
func TestTenantObservation_Judge(test *testing.T) {
	cases := []struct {
		name        string
		observation TenantObservation
		wantStatus  string
		wantReason  string
	}{
		{"3つそろえば ready で、理由は無い", TenantObservation{NamespaceExists: true, QuotaExists: true, PolicyExists: true}, StatusReady, ""},
		{"namespace が無ければ creating", TenantObservation{}, StatusCreating, "namespace がまだありません"},
		{"namespace を消している途中なら、理由にそう書く", TenantObservation{NamespaceExists: true, NamespaceTerminating: true, QuotaExists: true, PolicyExists: true}, StatusCreating, "namespace を消している途中です"},
		{"ResourceQuota が無ければ creating", TenantObservation{NamespaceExists: true, PolicyExists: true}, StatusCreating, "ResourceQuota がまだありません"},
		{"NetworkPolicy が無ければ creating", TenantObservation{NamespaceExists: true, QuotaExists: true}, StatusCreating, "NetworkPolicy がまだありません"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			state := testCase.observation.Judge()
			if state.Status != testCase.wantStatus {
				test.Errorf("%s のはずが %s でした", testCase.wantStatus, state.Status)
			}
			switch {
			case testCase.wantReason == "" && state.Reason != nil:
				test.Errorf("理由は無いはずが %q でした", *state.Reason)
			case testCase.wantReason != "" && (state.Reason == nil || *state.Reason != testCase.wantReason):
				test.Errorf("理由が %q のはずが %v でした", testCase.wantReason, state.Reason)
			}
		})
	}
}

// TestTenant_Matches は、DB の状態と判断が同じかの比べ方を確かめる。
func TestTenant_Matches(test *testing.T) {
	ready := TenantState{Status: StatusReady}
	waiting := TenantState{Status: StatusCreating, Reason: stringPointer("待ち")}
	cases := []struct {
		name   string
		tenant Tenant
		state  TenantState
		want   bool
	}{
		{"まだ一度も見ていなければ(NULL)、違う", Tenant{}, ready, false},
		{"ready で理由が無いのが同じなら、同じ", Tenant{Status: stringPointer(StatusReady)}, ready, true},
		{"status が違えば、違う", Tenant{Status: stringPointer(StatusCreating)}, ready, false},
		{"理由が同じなら、同じ", Tenant{Status: stringPointer(StatusCreating), Reason: stringPointer("待ち")}, waiting, true},
		{"理由が違えば、違う", Tenant{Status: stringPointer(StatusCreating), Reason: stringPointer("別")}, waiting, false},
		{"DB に理由があり、判断に無ければ、違う", Tenant{Status: stringPointer(StatusReady), Reason: stringPointer("待ち")}, ready, false},
		{"DB に理由が無く、判断にあれば、違う", Tenant{Status: stringPointer(StatusCreating)}, waiting, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := testCase.tenant.Matches(testCase.state); got != testCase.want {
				test.Errorf("%v のはずが %v でした", testCase.want, got)
			}
		})
	}
	if (Tenant{ID: "abc"}).Namespace() != "t-abc" {
		test.Error("namespace は t- + ID のはずです")
	}
}
