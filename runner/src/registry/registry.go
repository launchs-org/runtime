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
// options は、問い合わせの設定を足すためのもの(テストで偽物のレジストリの通信路を渡す)。認証は使わない。
func NewClient(timeout time.Duration, options ...remote.Option) *Client {
	return &Client{timeout: timeout, options: options}
}

// Resolve は、イメージを digest に固定した形(docker.io/library/nginx@sha256:...)にして返す。
//
//   - digest で指定されていれば(タグと digest の両方でも)、問い合わせずに、その digest を使う。
//   - タグで指定されていれば、レジストリに問い合わせる。マルチアーキテクチャのイメージは、まとめた方(index)の digest になる
//     (各ノードが自分のアーキテクチャのものを取れるようにするため)。
//   - 書き方が不正なら InputError(spec.image)。無ければ ErrImageNotFound、問い合わせの失敗は ErrRegistryUnavailable。
func (client *Client) Resolve(ctx context.Context, image string) (string, error) {
	reference, err := name.ParseReference(image)
	if err != nil {
		return "", model.NewInputError("spec.image", "イメージの書き方が正しくありません")
	}
	if digest, ok := reference.(name.Digest); ok {
		return pinned(digest, digest.DigestStr()), nil
	}

	queryCtx, cancel := context.WithTimeout(ctx, client.timeout)
	defer cancel()
	options := append([]remote.Option{remote.WithContext(queryCtx), remote.WithAuth(authn.Anonymous)}, client.options...)
	descriptor, err := remote.Head(reference, options...)
	if err != nil {
		return "", classify(err)
	}
	return pinned(reference, descriptor.Digest.String()), nil
}

// pinned は、レジストリの名前とリポジトリの名前に digest を付けた形にする。
// Docker Hub は、省略せずに docker.io から書く(同じ名前で別のレジストリを指さないようにするため)。
func pinned(reference name.Reference, digest string) string {
	host := reference.Context().RegistryStr()
	if host == dockerHubHost {
		host = "docker.io"
	}
	return fmt.Sprintf("%s/%s@%s", host, reference.Context().RepositoryStr(), digest)
}

// classify は、レジストリの失敗を、API で区別するエラーにする。
// 404、401、403 は「イメージが無い」とする。Docker Hub は、無いイメージにも 401 を返すため。
// それ以外(429、5xx、時間切れ、接続の失敗)は、レジストリの都合なので「問い合わせられない」とする。
func classify(err error) error {
	var transportErr *transport.Error
	if errors.As(err, &transportErr) {
		switch transportErr.StatusCode {
		case http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden:
			return model.ErrImageNotFound
		}
	}
	return fmt.Errorf("%w: %w", model.ErrRegistryUnavailable, err)
}
