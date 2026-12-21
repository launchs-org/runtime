package model

import "errors"

var (
	// ErrImageNotFound は、イメージがレジストリに無いことを表す(API では 400 image_not_found)。
	ErrImageNotFound = errors.New("イメージがレジストリに見つかりません")
	// ErrRegistryUnavailable は、レジストリに問い合わせられないことを表す(API では 502 registry_unavailable)。
	// 時間切れ、接続の失敗、レジストリの 5xx と 429 がこれに当たる。PaaS が後でやり直せば通ることがある。
	ErrRegistryUnavailable = errors.New("レジストリに問い合わせられません")
)
