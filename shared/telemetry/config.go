package telemetry

import "os"

// Config は監視の設定。サービスの config が LoadConfig で作り、Setup に渡す。
type Config struct {
	// ServiceName はトレースとメトリクスに付けるサービスの名前。環境変数 OTEL_SERVICE_NAME があればそちらを使う。
	ServiceName string
	// OTLPEnabled は、OTLP でトレース、メトリクス、ログを送るか。送り先が1つも指定されていなければ false にする。
	OTLPEnabled bool
}

// otlpEndpointVariables は、OTLP の送り先を決める OTel の標準の環境変数。
// どれか1つでも指定されていれば、送り先があるとみなす。
func otlpEndpointVariables() []string {
	return []string{
		"OTEL_EXPORTER_OTLP_ENDPOINT",
		"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT",
		"OTEL_EXPORTER_OTLP_METRICS_ENDPOINT",
		"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT",
	}
}

// LoadConfig は OTel の標準の環境変数から Config を作る。
// 送り先が無ければ OTLP では送らない(手元の開発で、受け口を立てなくても動かせるようにするため)。
// 送り先の中身(URL、ヘッダー、時間切れ)は、OTel の SDK が同じ環境変数から読む。
func LoadConfig(serviceName string) Config {
	config := Config{ServiceName: serviceName}
	for _, name := range otlpEndpointVariables() {
		if os.Getenv(name) != "" {
			config.OTLPEnabled = true
			break
		}
	}
	return config
}
