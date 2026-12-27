package rule

import (
	"errors"

	"github.com/launchs-org/shared/secret"
)

var (
	// ErrImageNotFound は、イメージがレジストリに無いことを表す(API では 400 image_not_found)。
	ErrImageNotFound = errors.New("イメージがレジストリに見つかりません")
	// ErrInvalidImage は、イメージの書き方が正しくないことを表す(API では 400 invalid_request。項目の場所は service が付ける)。
	// registry は API の項目名を知らないので、書き方の誤りはこの値で返し、場所は呼ぶ側が決める。
	ErrInvalidImage = errors.New("イメージの書き方が正しくありません")
	// ErrRegistryUnavailable は、レジストリに問い合わせられないことを表す(API では 502 registry_unavailable)。
	// 時間切れ、接続の失敗、レジストリの 5xx と 429、接続を許さない宛先(内部のアドレスなど)がこれに当たる。PaaS が後でやり直せば通ることがある。
	ErrRegistryUnavailable = errors.New("レジストリに問い合わせられません")
)

// ImageRef は、PaaS が送ったままのイメージ(タグのこともある)。
type ImageRef string

// String は文字列を返す。
func (ref ImageRef) String() string { return string(ref) }

// ImageDigest は、レジストリに問い合わせて固定した、digest 付きのイメージ(repo@sha256:...)。
// Kubernetes にはこちらを渡す。タグは後から中身が変わるので、同じ版で中身が混ざらないようにするため。
type ImageDigest string

// String は文字列を返す。
func (digest ImageDigest) String() string { return string(digest) }

// RegistryAuth は、非公開のレジストリからイメージを取る認証情報(Spec の image_pull_auth)。
type RegistryAuth struct {
	Username string
	Password secret.Value
}
