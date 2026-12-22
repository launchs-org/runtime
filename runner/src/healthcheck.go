package main

import "github.com/launchs-org/shared/health"

// isHealthcheck は、コンテナのヘルスチェック(`runner healthcheck`)として起動されたかを返す。
// distroless のイメージにはシェルも curl も無いので、バイナリ自身にヘルスチェックを持たせる。
func isHealthcheck(args []string) bool {
	return len(args) > 0 && args[0] == "healthcheck"
}

// healthcheck は、動いている自分自身の GET /healthz を呼び、200 が返るかを確かめる。
// /healthz は DB と Kubernetes への接続も確かめるので、どちらかが切れていれば失敗になる。
func healthcheck(addr string) error {
	return health.CheckHTTP(addr)
}
