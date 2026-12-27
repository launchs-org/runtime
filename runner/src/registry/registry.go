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

	"github.com/launchs-org/runner/base/rule"

	"github.com/distribution/reference"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

// dockerHubHost は、go-containerregistry が Docker Hub を指す名前。API では docker.io と書く。
const dockerHubHost = "index.docker.io"

// Client はレジストリに問い合わせて、イメージを digest に固定する。
type Client struct {
	timeout   time.Duration
	transport http.RoundTripper // guard の通信路
	options   []remote.Option
}

// NewClient は Client を作る。timeout は、1回の問い合わせの上限時間。
// 通信路は guard が作る(宛先の確認つき)。認証は、Resolve に渡されたときだけ使う。
// options は、問い合わせの設定を足すためのもの(テストで再試行の間隔を縮める)。通信路は上書きさせない。
func NewClient(timeout time.Duration, guard *Guard, options ...remote.Option) *Client {
	transport := guard.Transport()
	base := []remote.Option{remote.WithTransport(transport), remote.WithAuth(authn.Anonymous)}
	return &Client{timeout: timeout, transport: transport, options: append(base, options...)}
}

// Resolve は、イメージを digest に固定した形(docker.io/library/nginx@sha256:...)にして返す。
//
//   - digest で指定されていれば(タグと digest の両方でも)、問い合わせずに、その digest を使う。
//   - タグで指定されていれば、レジストリに問い合わせる。マルチアーキテクチャのイメージは、まとめた方(index)の digest になる
//     (各ノードが自分のアーキテクチャのものを取れるようにするため)。
//   - auth があれば、その認証で問い合わせる。認証の誤り(401、403)は ErrImageNotFound。
//   - 書き方が不正なら ErrInvalidImage(項目の場所は呼ぶ側が付ける)。無ければ ErrImageNotFound、問い合わせの失敗は ErrRegistryUnavailable。
//     エラーの文には、レジストリの応答の本文を入れない(HTTP の番号と種類だけ)。応答は他人が書けるので、ログに入れないため。
func (client *Client) Resolve(ctx context.Context, image rule.ImageRef, auth *rule.RegistryAuth) (rule.ImageDigest, error) {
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
	if auth != nil {
		options = append(options, client.authOptions(reference, *auth)...)
	}
	descriptor, err := remote.Head(reference, options...)
	if err != nil {
		return "", classify(err)
	}
	return pinned(reference, descriptor.Digest.String()), nil
}

// authOptions は、認証情報を使う問い合わせの設定を返す。後の設定が勝つので、匿名の認証と通信路を置き換える。
//
// go-containerregistry は、認証情報を、イメージのレジストリと、レジストリが 401 で示した token の取得先(realm)にだけ送る
// (realm は別のホストのことがある。Docker Hub がそう)。接続先の確認(Guard)は、どちらにも効く。
// https のレジストリ(名前から決まる)では、http への転送などで認証情報が平文で流れないように、https 以外の送信を止める。
func (client *Client) authOptions(reference name.Reference, auth rule.RegistryAuth) []remote.Option {
	options := []remote.Option{remote.WithAuth(&authn.Basic{Username: auth.Username, Password: auth.Password.Reveal()})}
	if reference.Context().Scheme() == "https" {
		options = append(options, remote.WithTransport(httpsOnlyAuth{inner: client.transport}))
	}
	return options
}

// httpsOnlyAuth は、Authorization の付いた要求を、https でしか送らない通信路。
type httpsOnlyAuth struct{ inner http.RoundTripper }

// RoundTrip は、認証の付いた平文の要求を断り、それ以外を inner に渡す。
func (transport httpsOnlyAuth) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Scheme != "https" && request.Header.Get("Authorization") != "" {
		return nil, errPlainAuth
	}
	return transport.inner.RoundTrip(request)
}

// errPlainAuth は、認証情報を平文で送ろうとしたことを表す。
var errPlainAuth = errors.New("認証情報は https でだけ送ります")

// parseReference は、イメージの書き方を、2つの読み方で確かめる。
// go-containerregistry は、`foo//bar` のような崩れた名前を通すことがあるので、
// Docker の標準の読み方(distribution/reference)でも確かめる。どちらかが断れば ErrInvalidImage。
func parseReference(image string) (name.Reference, error) {
	parsed, err := name.ParseReference(image)
	if err != nil {
		return nil, rule.ErrInvalidImage
	}
	if _, err := reference.ParseNormalizedNamed(image); err != nil {
		return nil, rule.ErrInvalidImage
	}
	return parsed, nil
}

// pinned は、レジストリの名前とリポジトリの名前に digest を付けた形にする。
// Docker Hub は、省略せずに docker.io から書く(同じ名前で別のレジストリを指さないようにするため)。
func pinned(reference name.Reference, digest string) rule.ImageDigest {
	host := reference.Context().RegistryStr()
	if host == dockerHubHost {
		host = "docker.io"
	}
	return rule.ImageDigest(fmt.Sprintf("%s/%s@%s", host, reference.Context().RepositoryStr(), digest))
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
			return fmt.Errorf("%w: HTTP %d", rule.ErrImageNotFound, transportErr.StatusCode)
		}
		return fmt.Errorf("%w: HTTP %d", rule.ErrRegistryUnavailable, transportErr.StatusCode)
	}
	switch {
	case errors.Is(err, errBlockedAddress):
		return fmt.Errorf("%w: 接続を許していない宛先", rule.ErrRegistryUnavailable)
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%w: 時間切れ", rule.ErrRegistryUnavailable)
	default:
		return fmt.Errorf("%w: 接続か応答の失敗", rule.ErrRegistryUnavailable)
	}
}
