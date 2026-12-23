package service

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/launchs-org/runner/api_key/model"
	"github.com/launchs-org/runner/base/auth"
	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

const (
	testAPIKeyID    = "0190a1b2-0000-7000-8000-0000000000e1"
	testKeyTenantID = sharedmodel.TenantID("0190a1b2-0000-7000-8000-0000000000c1")
)

// fakeAPIKeyStore は、1つの鍵と、1つの対象を持つ APIKeyStore の偽物。
type fakeAPIKeyStore struct {
	record    model.APIKeyRecord
	tenantID  sharedmodel.TenantID
	name      string
	err       error // Find の失敗
	targetErr error // Target の失敗
	found     int   // Find が呼ばれた回数
}

// Find は、決めた鍵を返す。
func (fake *fakeAPIKeyStore) Find(context.Context, string) (model.APIKeyRecord, error) {
	fake.found++
	return fake.record, fake.err
}

// Target は、決めた対象を返す。
func (fake *fakeAPIKeyStore) Target(context.Context, sharedmodel.WorkloadID) (sharedmodel.TenantID, string, error) {
	return fake.tenantID, fake.name, fake.targetErr
}

// newKeyAuth は、偽物の DB を使う AuthService と、正しい Workload の鍵を返す。
func newKeyAuth(test *testing.T, store *fakeAPIKeyStore) (*AuthService, string) {
	test.Helper()
	key, err := model.NewPaaSKey(strings.Repeat("p", 40))
	if err != nil {
		test.Fatal(err)
	}
	cipher, err := secret.NewCipher(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	if err != nil {
		test.Fatal(err)
	}
	token := cipher.APIToken(testAPIKeyID).Reveal()
	if store.record.TokenHash == nil {
		store.record.TokenHash = secret.HashAPIToken(token)
	}
	store.record.ID, store.record.TenantID = testAPIKeyID, testKeyTenantID
	return NewAuthService(key, store, cipher.APIToken), token
}

// TestAuthService_AuthenticateWorkloadKey は、Workload の鍵の、通る場合と断る場合を確かめる。
func TestAuthService_AuthenticateWorkloadKey(test *testing.T) {
	svc, token := newKeyAuth(test, &fakeAPIKeyStore{})
	principal, err := svc.Authenticate(test.Context(), token)
	if err != nil || principal.IsPaaS() || principal.KeyID() != testAPIKeyID {
		test.Fatalf("Workload の鍵として通るはずが %+v、%v でした", principal, err)
	}

	failure := errors.New("DB に届かない")
	cases := []struct {
		name   string
		store  *fakeAPIKeyStore
		change func(token string) string
		want   error
		found  int
	}{
		{"使えない鍵", &fakeAPIKeyStore{err: auth.ErrUnauthorized}, nil, auth.ErrUnauthorized, 1},
		{"ハッシュが違う", &fakeAPIKeyStore{record: model.APIKeyRecord{TokenHash: secret.HashAPIToken("x")}}, nil, auth.ErrUnauthorized, 1},
		{"ハッシュが空", &fakeAPIKeyStore{record: model.APIKeyRecord{TokenHash: []byte{}}}, nil, auth.ErrUnauthorized, 1},
		{"形が違えば DB を見ない", &fakeAPIKeyStore{}, func(token string) string { return token + "x" }, auth.ErrUnauthorized, 0},
		{"形は正しいが作り物の鍵は DB を見ない", &fakeAPIKeyStore{}, func(token string) string {
			return token[:len(token)-43] + strings.Repeat("A", 43)
		}, auth.ErrUnauthorized, 0},
		{"DB の失敗は 401 にしない", &fakeAPIKeyStore{err: failure}, nil, failure, 1},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			svc, token := newKeyAuth(test, testCase.store)
			if testCase.change != nil {
				token = testCase.change(token)
			}
			principal, err := svc.Authenticate(test.Context(), token)
			if !errors.Is(err, testCase.want) || principal.IsPaaS() || principal.KeyID() != "" || testCase.store.found != testCase.found {
				test.Errorf("%v のはずが %v でした(DB を %d 回)", testCase.want, err, testCase.store.found)
			}
			if err != nil && strings.Contains(err.Error(), token) {
				test.Error("エラーの文に鍵が出ています")
			}
		})
	}
}

// TestAuthService_Authorize は、対象の Workload が無いときと別の Tenant のときを、権限が無いのと同じに断ることを確かめる。
func TestAuthService_Authorize(test *testing.T) {
	permissions := []sharedmodel.PermissionRecord{{Action: "workload.scale", Workload: "api"}}
	failure := errors.New("DB に届かない")
	cases := []struct {
		name   string
		store  *fakeAPIKeyStore
		action rule.Action
		want   error
	}{
		{"許した対象", &fakeAPIKeyStore{tenantID: testKeyTenantID, name: "api"}, rule.ActionScale, nil},
		{"許していない操作", &fakeAPIKeyStore{tenantID: testKeyTenantID, name: "api"}, rule.ActionRead, auth.ErrForbidden},
		{"別の Tenant の同じ name", &fakeAPIKeyStore{tenantID: "other", name: "api"}, rule.ActionScale, auth.ErrForbidden},
		{"無い Workload", &fakeAPIKeyStore{targetErr: rule.ErrWorkloadNotFound}, rule.ActionScale, auth.ErrForbidden},
		{"DB の失敗", &fakeAPIKeyStore{targetErr: failure}, rule.ActionScale, failure},
	}
	for _, testCase := range cases {
		testCase.store.record.Permissions = permissions
		svc, token := newKeyAuth(test, testCase.store)
		principal, err := svc.Authenticate(test.Context(), token)
		if err != nil {
			test.Fatal(err)
		}
		if err := svc.Authorize(test.Context(), principal, testCase.action, "w-1"); !errors.Is(err, testCase.want) {
			test.Errorf("%s: %v のはずが %v でした", testCase.name, testCase.want, err)
		}
	}
	// PaaS の鍵は、対象を調べずに通す(無い Workload は、後の処理が 404 にする)
	svc, _ := newKeyAuth(test, &fakeAPIKeyStore{targetErr: failure})
	if err := svc.Authorize(test.Context(), auth.NewPaaSPrincipal(), rule.ActionScale, "w-1"); err != nil {
		test.Errorf("PaaS の鍵は通るはずが %v でした", err)
	}
}
