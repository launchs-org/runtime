package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/launchs-org/watcher/api_key/model"
)

// fakeKeys は、APIKeyStore と VersionObserver の偽物。
type fakeKeys struct {
	keys    []model.StaleKey
	listErr error
	revoked []string
}

// ListStale は決めた一覧を返す。
func (fake *fakeKeys) ListStale(context.Context) ([]model.StaleKey, error) {
	return fake.keys, fake.listErr
}

// Revoke は記録する。reused は、また今の版になっていたことにする。
func (fake *fakeKeys) Revoke(_ context.Context, key model.StaleKey, _ time.Time) (bool, error) {
	fake.revoked = append(fake.revoked, key.ID)
	return key.ID != "reused", nil
}

// VersionRunning は、running は残っている、broken は読めないと答える。
func (fake *fakeKeys) VersionRunning(_ context.Context, key model.StaleKey) (bool, error) {
	if key.ID == "broken" {
		return false, errors.New("読めません")
	}
	return key.ID == "running", nil
}

// TestAPIKeyStep_Run は、動いている版と読めない版の鍵を残し、ほかを使えなくすることを確かめる。
func TestAPIKeyStep_Run(test *testing.T) {
	fake := &fakeKeys{keys: []model.StaleKey{{ID: "broken"}, {ID: "running"}, {ID: "gone"}, {ID: "reused"}}}
	step := NewAPIKeyStep(fake, fake, func() time.Time { return time.Unix(0, 0) })
	if err := step.Run(test.Context()); err == nil {
		test.Error("読めない失敗が返るはずです")
	}
	if !slices.Equal(fake.revoked, []string{"gone", "reused"}) || step.Name() != "api_key" {
		test.Errorf("gone と reused だけを試すはずが %v でした", fake.revoked)
	}
	fake.listErr = errors.New("DB が落ちました")
	if err := step.Run(test.Context()); !errors.Is(err, fake.listErr) {
		test.Errorf("一覧の失敗が返るはずが %v でした", err)
	}
}
