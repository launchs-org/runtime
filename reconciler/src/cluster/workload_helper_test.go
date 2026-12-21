package cluster

import (
	"context"

	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/launchs-org/reconciler/model"
	"github.com/launchs-org/shared/secret"
)

// testWorkload は、manifest のテストに使う、決まった Workload。
// 秘密でない env と files、秘密の env と files、ポート、$ を含む command と args をすべて持つ。
func testWorkload() model.Workload {
	return model.Workload{
		ID: "0190a1b2-0000-7000-8000-0000000000aa", TenantID: testTenant().ID, Name: "web", Count: 2,
		Spec: model.Spec{
			Version: 1, ImageDigest: "docker.io/library/nginx@sha256:0000000000000000000000000000000000000000000000000000000000000001",
			Command: []string{"sh", "-c"}, Args: []string{"echo $(HOME) $$ $FOO"},
			Env: []model.EnvItem{
				{Name: "PLAIN", Value: secret.NewValue("plain-value")},
				{Name: "TOKEN", Value: secret.NewValue("secret-value"), Secret: true},
				{Name: "REF", Value: secret.NewValue("$(PLAIN)")},
			},
			Files: []model.FileItem{
				{Path: "/etc/app/config.txt", Content: secret.NewValue("config-body")},
				{Path: "/etc/app/key.pem", Content: secret.NewValue("key-body"), Secret: true},
			},
			Ports:     []model.Port{{Name: "http", Number: 80, Protocol: "http"}, {Name: "dns", Number: 53, Protocol: "udp"}},
			CPUMillis: 250, MemoryMiB: 256, EphemeralStorageMiB: 1024, StopGraceSeconds: 30, DeployTimeoutSeconds: 300,
		},
	}
}

// testOwner は、持ち主の Deployment(UID だけが要る)。
func testOwner() *appsv1.Deployment {
	owner := &appsv1.Deployment{}
	owner.Name = "web"
	owner.UID = types.UID("11111111-2222-3333-4444-555555555555")
	return owner
}

// alwaysWanted は、作ってよいと答える CreateGuard。
func alwaysWanted(context.Context) (bool, error) { return true, nil }
