package database

import "go.opentelemetry.io/otel/attribute"

// stateAttribute は、接続の状態(idle か used)の属性。
func stateAttribute(state string) attribute.KeyValue {
	return attribute.String("state", state)
}
