package model

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/launchs-org/runner/base/rule"
)

// maxHostLength と maxPathLength は、Route の host と path の長さの上限(バイト)。
// path は、host と合わせて DB の一意の索引(1行 2704 バイトまで)に収まる長さにする。
const (
	maxHostLength = 253
	maxPathLength = 1024
)

// newRouteHost は、公開するホスト名を確かめ、小文字にして返す。不正なら理由を list に足す。
// IP アドレスは、最後の部分が数字だけの名前として断る(DNS の最上位の名前に、数字だけのものは無い)。
func newRouteHost(list *rule.Problems, raw string) string {
	host := strings.ToLower(raw)
	label := regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	labels := strings.Split(host, ".")
	valid := len(host) <= maxHostLength && len(labels) >= 2 && strings.Trim(labels[len(labels)-1], "0123456789") != ""
	for _, part := range labels {
		valid = valid && label.MatchString(part)
	}
	if !valid {
		list.Add("host", "example.com のような DNS の名前にしてください(IP アドレス、ワイルドカード、ポート番号は使えません)")
	}
	return host
}

// newRoutePath は、パスを確かめ、末尾の / を取って返す。不正なら理由を list に足す。
//
// 使える文字を並べて許す形にするのは、Ingress コントローラーが path をルールの文にそのまま埋め込むため。
// Traefik は PathPrefix(`<path>`) を作るので、バッククォートを通すと、他の Tenant の host を奪うルールを書けてしまう。
func newRoutePath(list *rule.Problems, raw string) string {
	switch {
	case !regexp.MustCompile(`^/[A-Za-z0-9._~/-]*$`).MatchString(raw):
		list.Add("path", "/ で始め、英数字と - . _ ~ / だけにしてください")
		return raw
	case len(raw) > maxPathLength:
		list.Add("path", fmt.Sprintf("%d バイト以下にしてください", maxPathLength))
		return raw
	case raw == "/":
		return raw
	}
	path := strings.TrimSuffix(raw, "/")
	for _, segment := range strings.Split(path[1:], "/") {
		if segment == "" || segment == "." || segment == ".." {
			list.Add("path", "空の部分(//)と、. か .. だけの部分は使えません")
			break
		}
	}
	return path
}
