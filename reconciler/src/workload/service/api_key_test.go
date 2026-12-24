package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

const (
	firstKeyID = "0190a1b2-0000-7000-8000-0000000000c1"
	otherKeyID = "0190a1b2-0000-7000-8000-0000000000c2"
)

// fakeKeyStore は、鍵の行を1つだけ持つ偽物。winner があれば、先に別のリーダーが作ったことにする。
type fakeKeyStore struct {
	row     *model.APIKeyRecord
	winner  *model.APIKeyRecord
	lost    bool // 作っても読めない(版が切り替わった)
	created int
	err     error
}

// Active は、持っている行を返す。
func (fake *fakeKeyStore) Active(context.Context, sharedmodel.WorkloadID, int) (model.APIKeyRecord, bool, error) {
	if fake.err != nil || fake.row == nil || fake.lost {
		return model.APIKeyRecord{}, false, fake.err
	}
	return *fake.row, true, nil
}

// Create は、行を持つ。
func (fake *fakeKeyStore) Create(_ context.Context, _ sharedmodel.WorkloadID, _ int, row model.APIKeyRecord, _ time.Time) error {
	fake.created++
	fake.row = &row
	if fake.winner != nil {
		fake.row = fake.winner
	}
	return nil
}

// stepCipher は、テストの暗号化の鍵。
func stepCipher(test *testing.T) *secret.Cipher {
	test.Helper()
	cipher, err := secret.NewCipher("MDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDA=")
	if err != nil {
		test.Fatal(err)
	}
	return cipher
}

// stepSecrets は、鍵の行がまだ無い、秘密の値の出どころ。
func stepSecrets(test *testing.T) SecretSource {
	test.Helper()
	return SecretSource{Open: stepOpener(test), Keys: testIssuer(test, &fakeKeyStore{}, nil)}
}

// testIssuer は、決まった ID で鍵を作る。
func testIssuer(test *testing.T, store APIKeyStore, idErr error) *APIKeyIssuer {
	test.Helper()
	return NewAPIKeyIssuer(store, stepCipher(test).APIToken, func() (string, error) { return firstKeyID, idErr }, func() time.Time { return time.Unix(0, 0) }, "http://api")
}

// TestAPIKeyIssuer_Issue は、同じ鍵を渡し直すこと、作るのが重なったら勝った方を使うこと、ハッシュが合わなければ鍵を持たないことを確かめる。
func TestAPIKeyIssuer_Issue(test *testing.T) {
	hashOf := func(id string) []byte { return secret.HashAPIToken(stepCipher(test).APIToken(id).Reveal()) }
	broken := errors.New("DB が落ちました")
	cases := []struct {
		name        string
		store       *fakeKeyStore
		idErr       error
		wantID      string // 空なら失敗
		wantCreated int
		wantKeyErr  bool
	}{
		{name: "行が無ければ作る", store: &fakeKeyStore{}, wantID: firstKeyID, wantCreated: 1},
		{name: "行があれば作らず、同じ鍵を渡す", store: &fakeKeyStore{row: &model.APIKeyRecord{ID: otherKeyID, TokenHash: hashOf(otherKeyID)}}, wantID: otherKeyID},
		{name: "先に別のリーダーが作っていたら、そちらを使う", store: &fakeKeyStore{winner: &model.APIKeyRecord{ID: otherKeyID, TokenHash: hashOf(otherKeyID)}}, wantID: otherKeyID, wantCreated: 1},
		{name: "ハッシュが合わなければ、鍵の失敗を持たせる", store: &fakeKeyStore{row: &model.APIKeyRecord{ID: otherKeyID, TokenHash: hashOf(firstKeyID)}}, wantID: otherKeyID, wantKeyErr: true},
		{name: "作った鍵が読めなければ失敗", store: &fakeKeyStore{lost: true}, wantCreated: 1},
		{name: "読めなければ失敗", store: &fakeKeyStore{err: broken}},
		{name: "ID を作れなければ失敗", store: &fakeKeyStore{}, idErr: broken},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			key, err := testIssuer(test, testCase.store, testCase.idErr).Issue(test.Context(), "w", 1)
			if testCase.store.created != testCase.wantCreated || (err != nil) != (testCase.wantID == "") {
				test.Fatalf("作るのは %d 回のはずが %d 回、%v でした", testCase.wantCreated, testCase.store.created, err)
			}
			if err != nil {
				return
			}
			if key.ID != testCase.wantID || key.URL != "http://api" || errors.Is(key.Err, model.ErrAPIKeyMismatch) != testCase.wantKeyErr {
				test.Errorf("鍵 %s のはずが %+v でした", testCase.wantID, key)
			}
			want := stepCipher(test).APIToken(testCase.wantID).Reveal()
			if testCase.wantKeyErr {
				want = ""
			}
			if key.Token.Reveal() != want || (key.Err != nil && strings.Contains(key.Err.Error(), "lk_")) {
				test.Error("鍵の値が違うか、エラーに値が入っています")
			}
		})
	}
}

// TestSecretSource_Restore は、api_permissions のある版だけに鍵を付け、用意できなければ失敗にすることを確かめる。
func TestSecretSource_Restore(test *testing.T) {
	record := workloadRecord(test, "a", nil)
	store := &fakeKeyStore{}
	source := SecretSource{Keys: testIssuer(test, store, nil)}
	if workload, err := source.restore(test.Context(), record); err != nil || workload.Spec.APIKey != nil || store.created != 0 {
		test.Errorf("権限が無ければ鍵を作らないはずが %+v、%v でした", workload.Spec.APIKey, err)
	}
	record.Spec.HasPermissions = true
	if workload, err := source.restore(test.Context(), record); err != nil || workload.Spec.APIKey == nil {
		test.Errorf("鍵を付けるはずが %+v、%v でした", workload.Spec.APIKey, err)
	}
	store.err = errors.New("DB が落ちました")
	if _, err := source.restore(test.Context(), record); !errors.Is(err, store.err) {
		test.Errorf("用意できなければ失敗のはずが %v でした", err)
	}
}
