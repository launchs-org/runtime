package telemetry

import "go.opentelemetry.io/otel/attribute"

// serviceNameAttribute は、サービスの名前の属性(OTel の標準の key は service.name)。
func serviceNameAttribute(name string) attribute.KeyValue {
	return attribute.String("service.name", name)
}
