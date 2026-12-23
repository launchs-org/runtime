package model

import "github.com/launchs-org/runner/base/rule"

// addJobFields は、job だけの項目を確かめて入れ、long_running の項目が送られていたら断る。
// 効かない指定を受け付けると、PaaS が効いていると思い込むため。
func (spec *Spec) addJobFields(list *problemList, prefix string, input SpecInput, limits rule.Limits) {
	retries := pickSeconds(list, fieldPath(prefix, "retries"), input.Retries,
		secondsRange{fallback: defaultJobRetries, minimum: 0, maximum: limits.MaxJobRetries})
	timeout := pickSeconds(list, fieldPath(prefix, "timeout_seconds"), input.TimeoutSeconds,
		secondsRange{fallback: defaultJobTimeoutSeconds, minimum: 1, maximum: limits.MaxJobTimeoutSeconds})
	spec.retries, spec.timeoutSeconds = &retries, &timeout
	health := input.HealthCheck
	for _, item := range []struct {
		field string
		given bool
	}{
		{"deploy_timeout_seconds", input.DeployTimeoutSeconds != nil},
		{"ports", len(input.Ports) > 0},
		{"health_check", health != nil && (health.Readiness != nil || health.Liveness != nil)},
	} {
		if item.given {
			list.Add(fieldPath(prefix, item.field), "job では使えません")
		}
	}
}

// Retries は、job がやり直す回数を返す。long_running は nil。
func (spec Spec) Retries() *int { return spec.retries }

// TimeoutSeconds は、job の実行時間の上限を返す。long_running は nil。
func (spec Spec) TimeoutSeconds() *int { return spec.timeoutSeconds }
