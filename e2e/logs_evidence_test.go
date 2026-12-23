package e2e

import (
	"bufio"
	"context"
	"strings"
	"sync"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

// maxEvidenceLines は、失敗したときに出す、サービス 1 つあたりの行の上限。
const maxEvidenceLines = 1500

// evidence は、サービスの Pod のログを、流れてくるそばから集めたもの。
type evidence struct {
	mutex   sync.Mutex
	lines   []string
	dropped int // 上限を超えて、集めなかった行の数
}

// add は、1行を集める。うまくいった受け渡しの行は、量が多く、手がかりにならないので除く。
func (evidence *evidence) add(line string) {
	_, text, _ := strings.Cut(line, " ") // 先頭は、Kubernetes が付けた時刻
	if strings.TrimSpace(text) == "" || strings.Contains(line, "HTTP status=200") || strings.Contains(line, `"dropped":0}`) {
		return
	}
	evidence.mutex.Lock()
	defer evidence.mutex.Unlock()
	if len(evidence.lines) == maxEvidenceLines {
		evidence.dropped++
		return
	}
	evidence.lines = append(evidence.lines, line)
}

// followService は、サービスの今ある Pod のログを、これから出る分だけ集め続ける。テストが失敗していたら、最後に出す。
// 止めた Pod のログは、後からは読めない。Fluent Bit のログも、CI が最後に集める行数では、失敗した時刻まで届かないため。
func followService(test *testing.T, service string) {
	test.Helper()
	ctx, cancel := context.WithCancel(context.WithoutCancel(test.Context()))
	collected := &evidence{}
	var group sync.WaitGroup
	for _, pod := range servicePods(test, service) {
		tail := int64(0)
		stream, err := env.kube.CoreV1().Pods(platformNamespace).GetLogs(pod.Name, &corev1.PodLogOptions{Follow: true, Timestamps: true, TailLines: &tail}).Stream(ctx)
		if err != nil {
			cancel()
			test.Fatal(err)
		}
		group.Go(func() {
			// 読み終えた後の片付けなので、閉じる失敗は見ない
			defer func() { _ = stream.Close() }()
			scanner := bufio.NewScanner(stream)
			for scanner.Scan() {
				collected.add(scanner.Text())
			}
		})
	}
	test.Cleanup(func() {
		cancel()
		group.Wait()
		if test.Failed() {
			test.Logf("%s のログ(受け渡しがうまくいった行を除く。ほかに %d 行):\n%s", service, collected.dropped, strings.Join(collected.lines, "\n"))
		}
	})
}
