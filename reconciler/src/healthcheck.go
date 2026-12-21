package main

import "github.com/launchs-org/reconciler/config"

// isHealthcheck は、コンテナのヘルスチェック(`reconciler healthcheck`)として起動されたかを返す。
// distroless のイメージにはシェルも curl も無いので、バイナリ自身にヘルスチェックを持たせる。
// 確かめるのは、DB に接続でき、DB に記録したクラスタと今のクラスタが同じこと。
// リーダーかどうかは見ない(待機している台も正常なため)。
func isHealthcheck(args []string) bool {
	return len(args) > 0 && args[0] == "healthcheck"
}

// withoutTelemetryForHealthcheck は、ヘルスチェックのときは、監視のデータを送らない設定にして返す。
// ヘルスチェックは本物のサービスとは別のプロセスで、同じサービスの名前で、リーダーでない(gauge が 0)として
// データを送ると、動いているリーダーの gauge を 0 に乱す。ヘルスチェックの間隔ごとに送ることにもなる。
func withoutTelemetryForHealthcheck(args []string, cfg config.Config) config.Config {
	if isHealthcheck(args) {
		cfg.Telemetry.OTLPEnabled = false
	}
	return cfg
}
