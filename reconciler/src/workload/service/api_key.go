package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// APIKeyStore は、Workload の鍵の行を読み書きする(repository が満たす)。
type APIKeyStore interface {
	// Active は、その版の使える鍵を返す。無ければ false。
	Active(ctx context.Context, id sharedmodel.WorkloadID, version int) (model.APIKeyRecord, bool, error)
	// Create は、鍵の行を作る。その版の使える鍵がもうあれば、何もしない。
	Create(ctx context.Context, id sharedmodel.WorkloadID, version int, row model.APIKeyRecord, now time.Time) error
}

// APIKeyIssuer は、api_permissions のある版の鍵を用意する。
type APIKeyIssuer struct {
	store APIKeyStore
	token func(id string) secret.Value // 鍵の ID から鍵を作る(shared/secret の Cipher.APIToken)
	newID func() (string, error)
	now   func() time.Time
	url   string // Workload に渡す API の URL
}

// NewAPIKeyIssuer は APIKeyIssuer を作る。
func NewAPIKeyIssuer(store APIKeyStore, token func(id string) secret.Value, newID func() (string, error), now func() time.Time, url string) *APIKeyIssuer {
	return &APIKeyIssuer{store: store, token: token, newID: newID, now: now, url: url}
}

// Issue は、今の版の使える鍵を返す。無ければ作る。
//
// 行(ハッシュ)を先に書き、Secret は後で作る。鍵の文字列は ID から決まるので、間で落ちても、次の回に同じ鍵の Secret を作れる。
// リーダーが重なって同時に作っても、行は版ごとに1つなので(部分一意索引)、書いた後で読み直して、勝った方を使う。
func (issuer *APIKeyIssuer) Issue(ctx context.Context, id sharedmodel.WorkloadID, version int) (*model.APIKey, error) {
	row, found, err := issuer.store.Active(ctx, id, version)
	if err != nil {
		return nil, err
	}
	if !found {
		if row, err = issuer.create(ctx, id, version); err != nil {
			return nil, err
		}
	}
	key := &model.APIKey{ID: row.ID, Token: issuer.token(row.ID), URL: issuer.url}
	if !secret.MatchesAPIToken(key.Token.Reveal(), row.TokenHash) {
		key.Token, key.Err = secret.Value{}, fmt.Errorf("鍵 %s: %w", row.ID, model.ErrAPIKeyMismatch)
	}
	return key, nil
}

// create は、新しい鍵の行を作り、その版の使える鍵を読み直して返す。
func (issuer *APIKeyIssuer) create(ctx context.Context, id sharedmodel.WorkloadID, version int) (model.APIKeyRecord, error) {
	keyID, err := issuer.newID()
	if err != nil {
		return model.APIKeyRecord{}, fmt.Errorf("鍵の ID の発行: %w", err)
	}
	created := model.APIKeyRecord{ID: keyID, TokenHash: secret.HashAPIToken(issuer.token(keyID).Reveal())}
	if err := issuer.store.Create(ctx, id, version, created, issuer.now()); err != nil {
		return model.APIKeyRecord{}, err
	}
	row, found, err := issuer.store.Active(ctx, id, version)
	if err != nil {
		return model.APIKeyRecord{}, err
	}
	if !found {
		// 作った直後に使えなくなるのは、版が切り替わったとき。次の回に読み直してやり直す
		return model.APIKeyRecord{}, fmt.Errorf("版 %d の鍵を作りましたが、使えません", version)
	}
	slog.InfoContext(ctx, "Workload の鍵を作りました", "workload_id", id.String(), "spec_version", version, "key_id", row.ID)
	return row, nil
}

// SecretSource は、Workload に渡す秘密の値の出どころ(暗号化した値の復号と、実行基盤の API の鍵)。
type SecretSource struct {
	Open model.Opener
	Keys *APIKeyIssuer
}

// restore は、行を反映する Workload にし、api_permissions のある版なら鍵を付ける。
func (source SecretSource) restore(ctx context.Context, record model.WorkloadRecord) (model.Workload, error) {
	workload, err := record.Restore()
	if err != nil {
		return model.Workload{}, fmt.Errorf("Spec の復元: %w", err)
	}
	if !record.Spec.HasPermissions {
		return workload, nil
	}
	if workload.Spec.APIKey, err = source.Keys.Issue(ctx, record.ID, record.SpecVersion); err != nil {
		return model.Workload{}, fmt.Errorf("Workload の鍵の用意: %w", err)
	}
	return workload, nil
}
