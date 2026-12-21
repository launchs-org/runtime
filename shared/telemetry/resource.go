package telemetry

import "go.opentelemetry.io/otel/attribute"

// instanceIDAttribute は、プロセスを区別する ID の属性(OTel の標準の key は service.instance.id)。
func instanceIDAttribute(id string) attribute.KeyValue {
	return attribute.String("service.instance.id", id)
}

// serviceNameAttribute は、サービスの名前の属性(OTel の標準の key は service.name)。
func serviceNameAttribute(name string) attribute.KeyValue {
	return attribute.String("service.name", name)
}
