//go:build dbtest

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/logger/config"
	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/shared/database"
	"github.com/launchs-org/shared/telemetry"
)

const (
	testKey      = "test-ingest-key-0000000000000000"
	testTenant   = "0192f3a0-0000-7000-8000-00000000000a"
	testWorkload = "0192f3a0-0000-7000-8000-0000000000a1"
)

// testNow は、テストの「いま」。パーティションの日付が決まるよう、時計を固定する。
func testNow() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) }

// startApp は、同じ DB につながる logger を1台組み立て、受け取りの HTTP サーバーを立てる。
func startApp(test *testing.T, databaseURL string) (*application, *httptest.Server) {
	test.Helper()
	return startAppAt(test, databaseURL, testNow)
}

// startAppAt は、時計を決めて startApp と同じことをする。
// 片付けは、DB の時計と 5 分より違うと捨てないので、片付けを確かめるテストは、本物の時計を渡す。
func startAppAt(test *testing.T, databaseURL string, now func() time.Time) (*application, *httptest.Server) {
	test.Helper()
	cfg := config.Config{
		Telemetry: telemetry.Config{}, DatabaseURL: databaseURL, IngestKey: testKey,
		MaxLineBytes: 100, RetentionDays: 7, Access: config.Access{RetentionDays: 7, LimitPerMin: 1000}, MaintenanceInterval: time.Hour,
	}
	app, err := wire(test.Context(), cfg, now)
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(app.close)
	server := httptest.NewServer(app.server.Handler)
	test.Cleanup(server.Close)
	return app, server
}

// post は、受け取りに本文を送り、応答の番号を返す。
func post(test *testing.T, server *httptest.Server, token, body string) int {
	test.Helper()
	request, err := http.NewRequestWithContext(test.Context(), http.MethodPost, server.URL+"/ingest", strings.NewReader(body))
	if err != nil {
		test.Fatal(err)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		test.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	return response.StatusCode
}

// line は、Fluent Bit が送る形の1件を JSON で返す。
func line(moment, message string) string {
	encoded, err := json.Marshal(message)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf(`{"time":%q,"stream":"stdout","message":%s,"instance":"api-1","managed_by":"runner","tenant_id":%q,"workload_id":%q,"spec_version":"2"}`,
		moment, encoded, testTenant, testWorkload)
}

// rowCount は、logs の行の数を返す。
func rowCount(test *testing.T, db *gorm.DB, where string, args ...any) int64 {
	test.Helper()
	var count int64
	if err := db.Table("logs").Where(where, args...).Count(&count).Error; err != nil {
		test.Fatal(err)
	}
	return count
}

// openDB は、テスト用の DB に、確認のために接続する。
func openDB(test *testing.T, databaseURL string) *gorm.DB {
	test.Helper()
	db, err := database.Open(databaseURL)
	if err != nil {
		test.Fatal(err)
	}
	return db
}

// eventually は、条件が成り立つまで、短い間隔で確かめる(時間に頼って待たない)。
func eventually(test *testing.T, condition func() bool, message string) {
	test.Helper()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for !condition() {
		select {
		case <-deadline.C:
			test.Fatal(message)
		case <-ticker.C:
		}
	}
}

// TestIngest_EndToEnd は、鍵の確認、1件の不正で同じ本文のほかの行が巻き込まれないこと、
// パーティションが無い日の行をその場で作って書くことを、本物の DB で確かめる。
func TestIngest_EndToEnd(test *testing.T) {
	databaseURL := testdb.Create(test)
	_, server := startApp(test, databaseURL)
	db := openDB(test, databaseURL)

	if status := post(test, server, "", "["+line("2026-12-22T11:00:00Z", "x")+"]"); status != http.StatusUnauthorized {
		test.Fatalf("鍵なしは 401 のはずが %d でした", status)
	}
	if status := post(test, server, "wrong-key-000000000000000000000000", "["+line("2026-12-22T11:00:00Z", "x")+"]"); status != http.StatusUnauthorized {
		test.Fatalf("違う鍵は 401 のはずが %d でした", status)
	}
	if rowCount(test, db, "true") != 0 {
		test.Fatal("鍵が違うのに書かれました")
	}

	// 実行基盤のラベルの無い行、保存期間より古い行、読めない 1 件、NUL と壊れた UTF-8、長すぎる行を混ぜる
	other := `{"time":"2026-12-22T11:00:00Z","stream":"stdout","message":"他人","instance":"x","tenant_id":"` + testTenant + `"}`
	body := "[" + strings.Join([]string{
		line("2026-12-22T11:00:00.123456Z", "ok-1"), other, line("2026-11-01T00:00:00Z", "古い"), `7`,
		line("2026-12-22T11:00:01Z", "a\u0000b"), line("2026-12-22T11:00:02Z", strings.Repeat("あ", 100)),
	}, ",") + "]"
	if status := post(test, server, testKey, body); status != http.StatusOK {
		test.Fatalf("200 のはずが %d でした", status)
	}
	if count := rowCount(test, db, "true"); count != 3 {
		test.Fatalf("検証を通った 3 行だけが入るはずが %d 行でした", count)
	}
	if rowCount(test, db, "message = 'ab'") != 1 || rowCount(test, db, "message LIKE ?", "あ%…(切り詰めました)") != 1 {
		test.Error("NUL の除去と切り詰めが保存に反映されていません")
	}
	var partitions int64
	if err := db.Raw("SELECT count(*) FROM pg_inherits WHERE inhparent = 'logs'::regclass").Scan(&partitions).Error; err != nil || partitions != 1 {
		test.Errorf("その日のパーティションだけが作られるはずが %d 個でした(%v)", partitions, err)
	}
}

// TestIngest_TwoLoggersCreateSamePartition は、2台の logger が、無い日の行を同時に受けても、どちらも成功し、行が全部入ることを確かめる。
func TestIngest_TwoLoggersCreateSamePartition(test *testing.T) {
	databaseURL := testdb.Create(test)
	_, first := startApp(test, databaseURL)
	_, second := startApp(test, databaseURL)
	db := openDB(test, databaseURL)

	const rounds = 5
	var wg sync.WaitGroup
	statuses := make(chan int, rounds*2)
	for round := range rounds {
		// 毎回、まだパーティションの無い日(round 日前)の行を、2台に同時に送る
		moment := testNow().AddDate(0, 0, -round).Format(time.RFC3339)
		for _, server := range []*httptest.Server{first, second} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				statuses <- post(test, server, testKey, "["+line(moment, "same-day")+"]")
			}()
		}
	}
	wg.Wait()
	close(statuses)
	for status := range statuses {
		if status != http.StatusOK {
			test.Errorf("同時に受けて 200 のはずが %d でした", status)
		}
	}
	if count := rowCount(test, db, "true"); count != rounds*2 {
		test.Errorf("%d 行入るはずが %d 行でした", rounds*2, count)
	}
}

// TestMaintenance_OnlyLeaderRunsAndKeepsRecentData は、片付けがリーダーの1台だけで動き、
// 保存期間を過ぎた日だけが消え、先の日が作られ、消した Tenant のログだけが消えることを、本物の DB と配線で確かめる。
func TestMaintenance_OnlyLeaderRunsAndKeepsRecentData(test *testing.T) {
	databaseURL := testdb.Create(test)
	realNow := func() time.Time { return time.Now().UTC() }
	first, firstServer := startAppAt(test, databaseURL, realNow)
	second, _ := startAppAt(test, databaseURL, realNow)
	db := openDB(test, databaseURL)
	today := realNow()
	dayText := func(offset int) string { return today.AddDate(0, 0, offset).Format("2006-01-02") }

	// 残っている Tenant(A)と、消えた Tenant(B)のログを、古い日と今日に入れる
	err := db.Exec(`INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib,
		quota_volume_gib, quota_workloads, created_at, updated_at)
		VALUES (?, 'org', 't-a', 1, 2, 3, 4, 5, now(), now())`, testTenant).Error
	if err != nil {
		test.Fatal(err)
	}
	const deletedTenant = "0192f3a0-0000-7000-8000-00000000000b"
	for _, day := range []string{dayText(-12), dayText(-1), dayText(0)} {
		if err := db.Exec(fmt.Sprintf("CREATE TABLE logs_%s PARTITION OF logs FOR VALUES FROM ('%s 00:00:00+00') TO ('%s 00:00:00+00')",
			strings.ReplaceAll(day, "-", ""), day, nextDay(day))).Error; err != nil {
			test.Fatal(err)
		}
		for _, tenant := range []string{testTenant, deletedTenant} {
			if err := db.Exec(`INSERT INTO logs (time, tenant_id, workload_id, instance, spec_version, stream, message) VALUES (?, ?, ?, 'p', 1, 'stdout', 'm')`,
				day+" 12:00:00+00", tenant, testWorkload).Error; err != nil {
				test.Fatal(err)
			}
		}
	}
	_ = firstServer

	// 2台とも、リーダーの選出に参加する。仕事に入れたのは何台かを数える
	ctx, cancel := context.WithCancel(test.Context())
	var entered atomic.Int32
	var wg sync.WaitGroup
	for _, app := range []*application{first, second} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = app.leader.Run(ctx, func(leaderCtx context.Context) error {
				entered.Add(1)
				return app.loop.Run(leaderCtx)
			})
		}()
	}
	test.Cleanup(func() { cancel(); wg.Wait() })

	eventually(test, func() bool {
		var names []string
		_ = db.Raw("SELECT child.relname FROM pg_inherits JOIN pg_class child ON child.oid = inhrelid WHERE inhparent = 'logs'::regclass ORDER BY 1").Scan(&names).Error
		var want []string
		for offset := -1; offset <= 2; offset++ {
			want = append(want, "logs_"+strings.ReplaceAll(dayText(offset), "-", ""))
		}
		return strings.Join(names, ",") == strings.Join(want, ",")
	}, "古い日が捨てられ、今日から 2 日先までが作られるはずです")
	eventually(test, func() bool { return rowCount(test, db, "tenant_id = ?", deletedTenant) == 0 }, "消した Tenant のログが消えるはずです")

	if count := rowCount(test, db, "tenant_id = ?", testTenant); count != 2 {
		test.Errorf("残っている Tenant の昨日と今日のログ 2 行が残るはずが %d 行でした", count)
	}
	if entered.Load() != 1 {
		test.Errorf("仕事に入れるリーダーは 1 台のはずが %d 台でした", entered.Load())
	}
}

// nextDay は、YYYY-MM-DD の次の日を返す。
func nextDay(day string) string {
	parsed, err := time.Parse("2006-01-02", day)
	if err != nil {
		panic(err)
	}
	return parsed.AddDate(0, 0, 1).Format("2006-01-02")
}
