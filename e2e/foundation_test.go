package e2e

import (
	"context"
	"database/sql"
	"net/http"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// 段階 0(土台)の E2E テスト(dev-docs/plan.md)。

func TestRunner_HealthzWithoutKey(test *testing.T) {
	empty := ""
	response := send(test, request{method: http.MethodGet, path: "/healthz", authorization: &empty})
	expectStatus(test, response, http.StatusOK)
}

func TestRunner_APIRejectsMissingOrWrongKey(test *testing.T) {
	empty := ""
	wrong := "Bearer wrong-key"
	withoutScheme := env.paasAPIKey
	cases := []struct {
		name          string
		authorization *string
	}{
		{name: "鍵が無ければ 401", authorization: &empty},
		{name: "違う鍵なら 401", authorization: &wrong},
		{name: "Bearer が無ければ 401", authorization: &withoutScheme},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			response := send(test, request{method: http.MethodGet, path: "/api/v1/tenants", authorization: testCase.authorization})
			expectError(test, response, http.StatusUnauthorized, "unauthorized")
		})
	}
}

func TestRunner_UnknownPathIsNotFound(test *testing.T) {
	// 正しい鍵で、まだ無い API を呼ぶと、決まった形の 404 になる
	response := send(test, request{method: http.MethodGet, path: "/api/v1/unknown"})
	expectError(test, response, http.StatusNotFound, "not_found")

	empty := ""
	response = send(test, request{method: http.MethodGet, path: "/unknown", authorization: &empty})
	expectError(test, response, http.StatusNotFound, "not_found")
}

// migrate が、DB に検証用のクラスタの ID を記録している。
func TestMigrate_RecordedCluster(test *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	db, err := sql.Open("pgx", env.databaseURL)
	if err != nil {
		test.Fatal(err)
	}
	defer db.Close()
	var recorded string
	if err := db.QueryRowContext(ctx, "SELECT cluster_uid FROM cluster WHERE id = 1").Scan(&recorded); err != nil {
		test.Fatalf("クラスタの記録を読めません: %v", err)
	}

	kubeSystem, err := env.kube.CoreV1().Namespaces().Get(ctx, "kube-system", metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	if recorded != string(kubeSystem.UID) {
		test.Errorf("記録したクラスタの ID が %q のはずが %q でした", kubeSystem.UID, recorded)
	}
}
