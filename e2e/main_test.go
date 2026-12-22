// Package e2e は検証用の k3s に立てた実行基盤に対して、API を呼んで動きを確かめる(task e2e)。
//
// 実クラスタに触れないよう、テストを始める前に、つなぐ先が検証用の k3s であることを確かめ、違えば止まる。
// 確かめることは dev-docs/plan.md の各段階にある。
package e2e

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

// env はテストの設定。task e2e:run が環境変数で渡す。
//
// TestMain が1回だけ設定し、全テストが読む(go test の仕組み上、引数では渡せないため、グローバルに持つ)。
var env struct { //nolint:gochecknoglobals // 上のとおり
	runnerURL   string               // runner の URL
	paasAPIKey  string               // PaaS の鍵
	databaseURL string               // 検証用の DB(DB を直接確かめるテストで使う)
	collector   string               // OTel Collector のコンテナの名前(送られてきた監視のデータを、ログから確かめる)
	runner      string               // runner のコンテナの名前(ログを確かめる)
	loggerURL   string               // logger の URL(ホストの 127.0.0.1 に出したもの)
	loggerKey   string               // logger の受け取りの鍵(task k3s:up が作ったもの)
	ingress     string               // Ingress コントローラーの HTTP の入口(host:port)
	dockerCIDR  string               // Docker のネットワークの範囲(スロットで変わる)
	logger      string               // logger のコンテナの名前(止めて、また起動する。ログを確かめる)
	reconciler  string               // reconciler のコンテナの名前(止めて、また起動する)
	watcher     string               // watcher のコンテナの名前(止めて、また起動する)
	migration   string               // 作り方の移行のコンテナの名前(もう一度動かす)
	kube        kubernetes.Interface // 検証用の k3s
}

func TestMain(main *testing.M) {
	if err := setup(); err != nil {
		fmt.Fprintf(os.Stderr, "E2E テストを始められません: %v\n", err)
		os.Exit(1)
	}
	os.Exit(main.Run())
}

// setup は環境変数を読み、つなぐ先が検証用の k3s かを確かめる。
// 設定が無いときに飛ばさず失敗にするのは、確かめていないことに気づかないまま終わらないため。
func setup() error {
	required := map[string]*string{
		"E2E_RUNNER_URL":           &env.runnerURL,
		"E2E_PAAS_API_KEY":         &env.paasAPIKey,
		"E2E_DATABASE_URL":         &env.databaseURL,
		"E2E_COLLECTOR_CONTAINER":  &env.collector,
		"E2E_RUNNER_CONTAINER":     &env.runner,
		"E2E_LOGGER_URL":           &env.loggerURL,
		"E2E_LOGGER_INGEST_KEY":    &env.loggerKey,
		"E2E_LOGGER_CONTAINER":     &env.logger,
		"E2E_RECONCILER_CONTAINER": &env.reconciler,
		"E2E_WATCHER_CONTAINER":    &env.watcher,
		"E2E_MIGRATION_CONTAINER":  &env.migration,
		"E2E_INGRESS_ADDRESS":      &env.ingress,
		"E2E_DOCKER_CIDR":          &env.dockerCIDR,
	}
	for key, target := range required {
		*target = os.Getenv(key)
		if *target == "" {
			return fmt.Errorf("%s が設定されていません(task e2e で実行してください)", key)
		}
	}

	kubeconfig := os.Getenv("E2E_KUBECONFIG")
	if err := ensureDisposableKubeconfig(kubeconfig); err != nil {
		return err
	}
	// KUBECONFIG やホストの ~/.kube/config を読まず、指定したファイルだけを使う
	restConfig, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		return fmt.Errorf("kubeconfig の読み込み: %w", err)
	}
	clientset, err := kubernetes.NewForConfig(restConfig)
	if err != nil {
		return err
	}
	if err := ensureK3s(clientset); err != nil {
		return err
	}
	env.kube = clientset
	return nil
}

// ensureDisposableKubeconfig は、kubeconfig が task k3s:up の作ったものかを確かめる。
// ホストの ~/.kube/config(実クラスタのことがある)を誤って使わないため(dev-docs/rules.md の「安全」)。
func ensureDisposableKubeconfig(kubeconfig string) error {
	if kubeconfig == "" {
		return fmt.Errorf("E2E_KUBECONFIG が設定されていません(task e2e で実行してください)")
	}
	absolute, err := filepath.Abs(kubeconfig)
	if err != nil {
		return err
	}
	if filepath.Base(filepath.Dir(absolute)) != ".k3s" || filepath.Base(absolute) != "kubeconfig.host" {
		return fmt.Errorf("E2E_KUBECONFIG は task k3s:up が作る .k3s/kubeconfig.host にしてください: %s", absolute)
	}
	return nil
}

// ensureK3s は、つないだクラスタが k3s の1ノードだけかを確かめる。
// k3s はノードに node.kubernetes.io/instance-type=k3s を付ける。
func ensureK3s(clientset kubernetes.Interface) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	nodes, err := clientset.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("ノードの一覧の取得: %w", err)
	}
	if len(nodes.Items) != 1 {
		return fmt.Errorf("検証用の k3s はノードが1つのはずが %d あります。つなぐ先を確かめてください", len(nodes.Items))
	}
	if instanceType := nodes.Items[0].Labels["node.kubernetes.io/instance-type"]; instanceType != "k3s" {
		return fmt.Errorf("つなぐ先が k3s ではありません(instance-type=%q)。つなぐ先を確かめてください", instanceType)
	}
	return nil
}
