package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// follower は、つないでいる追尾。
type follower struct {
	scanner *bufio.Scanner
	lastID  string // 最後に受け取った id
	close   func()
}

// follow は、Workload のログの追尾をつなぐ。
func follow(test *testing.T, workloadID, query, lastEventID string) *follower {
	test.Helper()
	ctx, cancel := context.WithTimeout(test.Context(), 3*time.Minute)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, env.runnerURL+"/api/v1/workloads/"+workloadID+"/logs?follow=true"+query, nil)
	if err != nil {
		test.Fatal(err)
	}
	request.Header.Set("Authorization", *paasAuthorization())
	if lastEventID != "" {
		request.Header.Set("Last-Event-ID", lastEventID)
	}
	// 普通の呼び出しの時間の上限(httpClient)は、長く続く追尾には使えない
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		test.Fatalf("追尾をつなげません: %v", err)
	}
	closer := func() {
		cancel()
		_ = response.Body.Close() // テストの後片付け
	}
	test.Cleanup(closer)
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" {
		test.Fatalf("追尾が始まりません: %d %s", response.StatusCode, response.Header.Get("Content-Type"))
	}
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	return &follower{scanner: scanner, close: closer}
}

// next は、次の行の本文を返す。位置だけのイベントは、id を覚えて読み飛ばす。閉じられたら false。
func (stream *follower) next(test *testing.T) (string, bool) {
	test.Helper()
	for stream.scanner.Scan() {
		line := stream.scanner.Text()
		if id, found := strings.CutPrefix(line, "id: "); found {
			stream.lastID = id
		}
		if data, found := strings.CutPrefix(line, "data: "); found {
			var entry struct {
				Message string `json:"message"`
			}
			if err := json.Unmarshal([]byte(data), &entry); err != nil {
				test.Fatalf("data を読めません: %v(%s)", err, data)
			}
			return entry.Message, true
		}
	}
	return "", false
}

// readAll は、want の行がすべて来るまで読む。seen には受け取ったイベントの id と行を足し、同じ id が2回来たら失敗にする。
// 前の読み込みで受け取った行(seen にある)は、待たない。順番が入れ替わって先に来た行は、つなぎ直した後には来ないため。
//
// 順番は確かめない。追尾は保存された順に返すので、ログの送り直し(ほかのテストが logger を止める)があると、
// 出力した順とは入れ替わる。
func (stream *follower) readAll(test *testing.T, want []string, seen map[string]string) {
	test.Helper()
	missing := map[string]bool{}
	for _, message := range want {
		missing[message] = true
	}
	for _, message := range seen {
		delete(missing, message)
	}
	for len(missing) > 0 {
		message, ok := stream.next(test)
		if !ok {
			test.Fatalf("%v が来る前に閉じました: %v", missing, stream.scanner.Err())
		}
		if _, found := seen[stream.lastID]; found {
			test.Fatalf("同じ行が2回来ました: %s", message)
		}
		seen[stream.lastID] = message
		delete(missing, message)
	}
}

// tickNumbers は、from から to までの TICK の行。
func tickNumbers(from, to int) []string {
	var result []string
	for number := from; number <= to; number++ {
		result = append(result, "TICK-"+strconv.Itoa(number))
	}
	return result
}

// TestLogsAPI_Follow は、追尾で後から出たログが流れ、つなぎ直しで抜けも重複も無く続き、
// 30 秒を超えてつながり、Workload が消えると閉じることを確かめる。
func TestLogsAPI_Follow(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-logs-follow", nil)
	script := `number=0; while true; do number=$((number+1)); echo "TICK-$number"; sleep 1; done`
	created := createWorkload(test, tenantRow.ID, workloadBody("follow", 1, map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", script},
	}))
	waitRunning(test, created.ID, 1)

	// since を付けると、最初の行から流れる
	since := "&since=2000-01-01T00:00:00Z"
	first := follow(test, created.ID, since, "")
	seen := map[string]string{}
	first.readAll(test, tickNumbers(1, 5), seen)
	resume := first.lastID
	first.close()

	// 切っていた間の分も、続きから来る。runner の読み書きの期限(30 秒)を超えてつながり続ける
	time.Sleep(3 * time.Second)
	started := time.Now()
	second := follow(test, created.ID, since, resume)
	// 1回目で受け取った行は seen にあるので、送り直されれば失敗する
	second.readAll(test, tickNumbers(6, 50), seen)
	if elapsed := time.Since(started); elapsed < 30*time.Second {
		test.Errorf("30 秒を超えてつながるはずが %v でした", elapsed)
	}

	// since が無ければ、つないだ後のものから
	live := follow(test, created.ID, "", "")
	if message, ok := live.next(test); !ok || message == "TICK-1" {
		test.Errorf("新しい行が来るはずが %q、%v でした", message, ok)
	}

	deleteWorkload(test, created.ID)
	for {
		if _, ok := second.next(test); !ok {
			break
		}
	}
	if err := second.scanner.Err(); err != nil {
		test.Errorf("Workload が消えたら、runner が閉じるはずが %v でした", err)
	}
}
