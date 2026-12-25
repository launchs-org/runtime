package model

import (
	"errors"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	sharedmodel "github.com/launchs-org/shared/model"
)

const (
	// maxAccessTextBytes は、パスとホスト名の長さの上限。超えたら切る。
	maxAccessTextBytes = 2048
	// maxMethodBytes は、メソッドの長さの上限。HTTP のメソッドは、好きな文字列を送れるため。
	maxMethodBytes = 32
)

// 捨てる理由(アクセスログだけのもの)。
var (
	// ErrUnknownRoute は、どの Route にも当たらないか、もう無い Route のものであることを表す。
	ErrUnknownRoute = errors.New("Route がありません")
	// ErrRateLimited は、1 つの Route の、1 分の上限を超えたことを表す。
	ErrRateLimited = errors.New("1 分の上限を超えました")
)

// RawAccess は、入口のアクセスログの1件。まだ検証していない値。
// どの入口(Ingress コントローラー)でも同じ形にして送ること。入口ごとの項目名は、送る側(Fluent Bit の設定)で直す。
type RawAccess struct {
	Time          string `json:"time"`           // 要求を受け始めた時刻(RFC 3339)
	RouteName     string `json:"route_name"`     // 実行基盤が Route に付けた名前(r-<ID>)
	TenantName    string `json:"tenant_name"`    // 実行基盤が Tenant に付けた名前(t-<ID>)
	Method        string `json:"method"`         //
	Host          string `json:"host"`           //
	Path          string `json:"path"`           //
	Status        int    `json:"status"`         // 相手に返した番号
	DurationNanos int64  `json:"duration_nanos"` // 応答を返し終わるまで
	SentBytes     int64  `json:"sent_bytes"`     // 応答の本文の大きさ
	// Client は接続元。信用できる中継を通ったときは、「, 」でつないだ並びで、後ろほど、入口に近い
	Client string `json:"client"`
}

// RouteOwner は、Route の持ち主と、向け先。
type RouteOwner struct {
	TenantID   sharedmodel.TenantID
	WorkloadID sharedmodel.WorkloadID
}

// Access は、検証を通った1件のアクセス。
type Access struct {
	Time      time.Time
	RouteID   sharedmodel.RouteID
	Tenant    sharedmodel.TenantID // 送られてきた Tenant。Owner と同じでなければ捨てる
	Owner     RouteOwner           // DB から引いた持ち主
	Method    string
	Host      string
	Path      string // ? から後ろを除いたもの
	Status    int
	Duration  time.Duration
	SentBytes int64
	ClientIP  string // 残さない設定か、分からなければ空
}

// AccessPolicy は、受け取った1件を Access にする決まり。
type AccessPolicy struct {
	entries      EntryPolicy // 時刻の決まりは、ログと同じ
	keepClientIP bool
	proxies      []netip.Prefix // 自分たちの中継の範囲。接続元の並びから除く
}

// NewAccessPolicy は AccessPolicy を作る。keepClientIP が false なら、接続元を残さない。
// proxies は、入口の前に置いた、自分たちの中継(cloudflared など)の範囲。
func NewAccessPolicy(retention Retention, keepClientIP bool, proxies []netip.Prefix) AccessPolicy {
	return AccessPolicy{entries: EntryPolicy{retention: retention}, keepClientIP: keepClientIP, proxies: proxies}
}

// Retention は、保存期間を返す。
func (policy AccessPolicy) Retention() Retention {
	return policy.entries.retention
}

// Build は、受け取った1件を検証して Access にする。持ち主(Owner)は、まだ入らない。
func (policy AccessPolicy) Build(raw RawAccess, now time.Time) (Access, error) {
	routeID, routeOK := idFromName(raw.RouteName, "r-")
	tenantID, tenantOK := idFromName(raw.TenantName, "t-")
	if !routeOK || !tenantOK {
		return Access{}, ErrUnknownRoute
	}
	if raw.Status < 100 || raw.Status > 999 || raw.DurationNanos < 0 || raw.SentBytes < 0 {
		return Access{}, ErrMalformed
	}
	moment, err := policy.entries.resolveTime(raw.Time, now)
	if err != nil {
		return Access{}, err
	}
	path, _, _ := strings.Cut(raw.Path, "?") // 送る側でも落とすが、設定を間違えても残さない
	access := Access{
		Time: moment, RouteID: sharedmodel.RouteID(routeID), Tenant: sharedmodel.TenantID(tenantID),
		Method: clip(raw.Method, maxMethodBytes), Host: clip(raw.Host, maxAccessTextBytes), Path: clip(path, maxAccessTextBytes),
		Status: raw.Status, Duration: time.Duration(raw.DurationNanos), SentBytes: raw.SentBytes,
	}
	if policy.keepClientIP {
		access.ClientIP = policy.clientIP(raw.Client)
	}
	return access, nil
}

// idFromName は、実行基盤が付けた名前(先頭の印と UUID)から ID を読む。
func idFromName(name, prefix string) (string, bool) {
	rest, found := strings.CutPrefix(name, prefix)
	if !found {
		return "", false
	}
	return normalizeUUID(rest)
}

// clientIP は、接続元の並びを後ろから見て、自分たちの中継でない、最初の1つを返す。
// それより前は、相手が好きに書ける値なので使わない。IP でないものに当たったら、空(分からない)にする。全部が中継なら、いちばん前を返す。
func (policy AccessPolicy) clientIP(client string) string {
	parts := strings.Split(client, ",")
	found := ""
	for index := len(parts) - 1; index >= 0; index-- {
		address, err := netip.ParseAddr(strings.TrimSpace(parts[index]))
		if err != nil {
			return ""
		}
		address = address.Unmap().WithZone("")
		found = address.String()
		if !policy.isProxy(address) {
			break
		}
	}
	return found
}

// isProxy は、自分たちの中継の範囲かを返す。
func (policy AccessPolicy) isProxy(address netip.Addr) bool {
	for _, prefix := range policy.proxies {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}

// clip は、DB に入らない値を除き、limit バイトを超えたら、文字の途中で切らずに切る。
func clip(value string, limit int) string {
	value = sanitize(value)
	if len(value) <= limit {
		return value
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut]
}
