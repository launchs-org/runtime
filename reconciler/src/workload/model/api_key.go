package model

import (
	"errors"

	"github.com/launchs-org/shared/secret"
)

// ErrAPIKeyMismatch は、DB にある鍵のハッシュが、今の暗号化の鍵から作る鍵のものと違うことを表す(暗号化の鍵を変えたとき)。
var ErrAPIKeyMismatch = errors.New("Workload の鍵を作り直せません(暗号化の鍵が、鍵を作ったときと違います)")

// APIKey は、Workload に渡す、実行基盤の API の鍵。
type APIKey struct {
	ID    string
	Token secret.Value
	URL   string // 実行基盤の API の URL
	// Err は、Token を作れなかった理由。Secret を作る回だけを失敗にするため、ここに持つ
	// (秘密の値の復号と同じく、台数を減らす回などを止めないため)。
	Err error
}

// APIKeyRecord は、DB の workload_api_keys の、使える鍵の1行。鍵そのものは無く、ハッシュだけ。
type APIKeyRecord struct {
	ID        string
	TokenHash []byte
}
