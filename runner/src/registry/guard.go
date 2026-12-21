package registry

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// errBlockedAddress は、接続先が、許していない宛先(内部のアドレスなど)だったことを表す。
var errBlockedAddress = errors.New("接続を許していない宛先です")

// blockedPrefixes は、インターネットの上の公開のアドレスではない範囲。接続を断る。
// netip の IsGlobalUnicast などだけでは、100.64.0.0/10(CGNAT)、198.18.0.0/15、240.0.0.0/4、
// NAT64(64:ff9b::/96)、6to4(2002::/16)などが通ってしまうので、範囲を並べて見る。
// PaaS が送ったイメージの名前で、実行基盤が内部のサービスへ問い合わせてしまう(SSRF)のを防ぐため。
func blockedPrefixes() []netip.Prefix {
	texts := []string{
		// IPv4
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
		"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		// IPv6
		"::/96", "::1/128", "::ffff:0:0/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64",
		// 2000::/3(グローバルユニキャスト)の中の、公開でない特別用途の範囲。2000::/3 の外は、下の Check がまとめて断る
		"2001::/23", "2001::/32", "2001:db8::/32", "2002::/16", "3fff::/20", "fc00::/7", "fe80::/10", "ff00::/8",
	}
	prefixes := make([]netip.Prefix, 0, len(texts))
	for _, text := range texts {
		prefixes = append(prefixes, netip.MustParsePrefix(text))
	}
	return prefixes
}

// globalIPv6 は、IPv6 で、インターネットの公開のアドレスとして割り当てられている範囲(2000::/3)を返す(グローバル変数を避けるため関数にする)。
// これの外(fec0::/10 のサイトローカル、64:ff9b::/96 の NAT64、::ffff:0:0:0/96 の変換用など)は、一覧に漏れがあっても断るため、
// 「許す範囲」を先に絞る形にしている。
func globalIPv6() netip.Prefix { return netip.MustParsePrefix("2000::/3") }

// Guard は、レジストリへの接続を、許した宛先だけに絞る。
// 名前の解決の後、実際に接続する IP を見るので、DNS を書き換える攻撃(rebinding)や、リダイレクト、
// 認証の取得先(token の realm)で内部のアドレスに向けられても、同じ確認を通る。
type Guard struct {
	blocked []netip.Prefix
	allowed []netip.Prefix // 環境変数で足した、接続してよい範囲(閉じたネットワークの中の自前のレジストリなど)
}

// NewGuard は Guard を作る。allowed は、公開のアドレスでなくても接続してよい範囲。
func NewGuard(allowed []netip.Prefix) *Guard {
	return &Guard{blocked: blockedPrefixes(), allowed: allowed}
}

// Check は、接続しようとしている宛先(IP:ポート)を確かめる。許さない宛先なら errBlockedAddress。
func (guard *Guard) Check(address string) error {
	addrPort, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: 宛先を読めません", errBlockedAddress)
	}
	addr := addrPort.Addr().WithZone("")
	// IPv4 を IPv6 の形で書いた宛先(::ffff:127.0.0.1)も、IPv4 として見る
	addr = addr.Unmap()
	for _, prefix := range guard.allowed {
		if prefix.Contains(addr) {
			return nil
		}
	}
	if !addr.IsGlobalUnicast() || (addr.Is6() && !globalIPv6().Contains(addr)) {
		return errBlockedAddress
	}
	for _, prefix := range guard.blocked {
		if prefix.Contains(addr) {
			return errBlockedAddress
		}
	}
	return nil
}

// control は、net.Dialer の Control に渡す関数。名前の解決が終わり、接続する直前に呼ばれる。
func (guard *Guard) control(_, address string, _ syscall.RawConn) error {
	return guard.Check(address)
}

// Transport は、接続の直前に宛先を確かめる通信路を作る。
// 環境変数のプロキシは使わない(Proxy を nil にする)。プロキシ経由だと、接続先がプロキシになり、確認が効かないため。
func (guard *Guard) Transport() http.RoundTripper {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second, Control: guard.control}
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	}
}
