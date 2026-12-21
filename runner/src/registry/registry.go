// Package registry は、コンテナレジストリへの問い合わせを持つ。
// タグで指定されたイメージを、受け取ったときに digest に固定するために使う。
// タグは後から中身が変わるので、そのままだと、作り直された Instance だけが新しい中身を取り、同じ版で中身が混ざる。
package registry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/distribution/reference"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"

	"github.com/launchs-org/runner/model"
)

// dockerHubHost は、go-containerregistry が Docker Hub を指す名前。API では docker.io と書く。
const dockerHubHost = "index.docker.io"

// Client はレジストリに問い合わせて、イメージを digest に固定する。
type Client struct {
	timeout time.Duration
	options []remote.Option
}

// NewClient は Client を作る。timeout は、1回の問い合わせの上限時間。
// 通信路は guard が作る(宛先の確認つき)。認証は使わない。
// options は、問い合わせの設定を足すためのもの(テストで再試行の間隔を縮める)。通信路は上書きさせない。
func NewClient(timeout time.Duration, guard *Guard, options ...remote.Option) *Client {
	base := []remote.Option{remote.WithTransport(guard.Transport()), remote.WithAuth(authn.Anonymous)}
	return &Client{timeout: timeout, options: append(base, options...)}
}

// Resolve は、イメージを digest に固定した形(docker.io/library/nginx@sha256:...)にして返す。
//
//   - digest で指定されていれば(タグと digest の両方でも)、問い合わせずに、その digest を使う。
//   - タグで指定されていれば、レジストリに問い合わせる。マルチアーキテクチャのイメージは、まとめた方(index)の digest になる
//     (各ノードが自分のアーキテクチャのものを取れるようにするため)。
//   - 書き方が不正なら ErrInvalidImage(項目の場所は呼ぶ側が付ける)。無ければ ErrImageNotFound、問い合わせの失敗は ErrRegistryUnavailable。
//     エラーの文には、レジストリの応答の本文を入れない(HTTP の番号と種類だけ)。応答は他人が書けるので、ログに入れないため。
func (client *Client) Resolve(ctx context.Context, image model.ImageRef) (model.ImageDigest, error) {
	reference, err := parseReference(image.String())
	if err != nil {
		return "", err
	}
	if digest, ok := reference.(name.Digest); ok {
		return pinned(digest, digest.DigestStr()), nil
	}

	queryCtx, cancel := context.WithTimeout(ctx, client.timeout)
	defer cancel()
	options := append([]remote.Option{remote.WithContext(queryCtx)}, client.options...)
	descriptor, err := remote.Head(reference, options...)
	if err != nil {
		return "", classify(err)
	}
	return pinned(reference, descriptor.Digest.String()), nil
}

// parseReference は、イメージの書き方を、2つの読み方で確かめる。
// go-containerregistry は、`foo//bar` のような崩れた名前を通すことがあるので、
// Docker の標準の読み方(distribution/reference)でも確かめる。どちらかが断れば ErrInvalidImage。
func parseReference(image string) (name.Reference, error) {
	parsed, err := name.ParseReference(image)
	if err != nil {
		return nil, model.ErrInvalidImage
	}
	if _, err := reference.ParseNormalizedNamed(image); err != nil {
		return nil, model.ErrInvalidImage
	}
	return parsed, nil
}

// pinned は、レジストリの名前とリポジトリの名前に digest を付けた形にする。
// Docker Hub は、省略せずに docker.io から書く(同じ名前で別のレジストリを指さないようにするため)。
func pinned(reference name.Reference, digest string) model.ImageDigest {
	host := reference.Context().RegistryStr()
	if host == dockerHubHost {
		host = "docker.io"
	}
	return model.ImageDigest(fmt.Sprintf("%s/%s@%s", host, reference.Context().RepositoryStr(), digest))
}

// classify は、レジストリの失敗を、API で区別するエラーにする。
// 404、401、403 は「イメージが無い」とする。Docker Hub は、無いイメージにも 401 を返すため。
// それ以外(429、5xx、時間切れ、接続の失敗、許さない宛先)は、レジストリの都合なので「問い合わせられない」とする。
// エラーの文には、HTTP の番号と失敗の種類だけを入れ、応答の本文や元のエラーの文は入れない(他人が書ける文字列なので)。
func classify(err error) error {
	var transportErr *transport.Error
	if errors.As(err, &transportErr) {
		switch transportErr.StatusCode {
		case http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden:
			return fmt.Errorf("%w: HTTP %d", model.ErrImageNotFound, transportErr.StatusCode)
		}
		return fmt.Errorf("%w: HTTP %d", model.ErrRegistryUnavailable, transportErr.StatusCode)
	}
	switch {
	case errors.Is(err, errBlockedAddress):
		return fmt.Errorf("%w: 接続を許していない宛先", model.ErrRegistryUnavailable)
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%w: 時間切れ", model.ErrRegistryUnavailable)
	default:
		return fmt.Errorf("%w: 接続か応答の失敗", model.ErrRegistryUnavailable)
	}
}
