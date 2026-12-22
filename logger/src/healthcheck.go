package main

import (
	"github.com/launchs-org/logger/config"
	"github.com/launchs-org/shared/health"
)

// isHealthcheck は、コンテナのヘルスチェック(`logger healthcheck`)として起動されたかを返す。
// distroless のイメージにはシェルも curl も無いので、バイナリ自身にヘルスチェックを持たせる。
func isHealthcheck(args []string) bool {
	return len(args) > 0 && args[0] == "healthcheck"
}

// healthcheck は、動いている自分自身の GET /healthz を呼び、200 が返るかを確かめる。
// /healthz は DB に接続できるかを確かめる。リーダーかどうかは見ない(待機している台も正常なため)。
func healthcheck(cfg config.Config) error {
	return health.CheckHTTP(cfg.Addr)
}
