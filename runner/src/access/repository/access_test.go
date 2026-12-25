//go:build dbtest

package repository

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/runner/access/model"
	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
)

// アクセスログを持つ Route と、混ざってはいけない別の Route。
const (
	ownRoute   = sharedmodel.RouteID("01997a3e-0000-7000-8000-0000000000c1")
	otherRoute = sharedmodel.RouteID("01997a3e-0000-7000-8000-0000000000c2")
)

// newRepository は、2 日分のアクセスログ(own は a から e の 5 件)を持つ、使い捨ての DB を作る。
func newRepository(test *testing.T) *AccessRepository {
	test.Helper()
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	const row = `'01997a3e-0000-7000-8000-0000000000a1', '01997a3e-0000-7000-8000-0000000000b1', 'GET', `
	for _, statement := range []string{
		`CREATE TABLE access_logs_20261224 PARTITION OF access_logs FOR VALUES FROM ('2026-12-24 00:00:00+00') TO ('2026-12-25 00:00:00+00')`,
		`CREATE TABLE access_logs_20261225 PARTITION OF access_logs FOR VALUES FROM ('2026-12-25 00:00:00+00') TO ('2026-12-26 00:00:00+00')`,
		`INSERT INTO access_logs (route_id, time, tenant_id, workload_id, method, host, path, status, duration_micros, sent_bytes, client_ip) VALUES
			('` + ownRoute.String() + `', '2026-12-24 23:00:00+00', ` + row + `'a', '/api/x', 200, 1500, 7, '203.0.113.9'),
			('` + ownRoute.String() + `', '2026-12-25 00:00:00+00', ` + row + `'b', '/api%', 404, 1, 1, NULL),
			('` + ownRoute.String() + `', '2026-12-25 00:00:00+00', ` + row + `'c', '/web', 499, 1, 1, NULL),
			('` + ownRoute.String() + `', '2026-12-25 01:00:00+00', ` + row + `'d', '/api/y', 500, 1, 1, NULL),
			('` + ownRoute.String() + `', '2026-12-25 02:00:00+00', ` + row + `'e', '/', 200, 1, 1, NULL),
			('` + otherRoute.String() + `', '2026-12-25 01:00:00+00', ` + row + `'other', '/api/x', 200, 1, 1, NULL)`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			test.Fatal(err)
		}
	}
	return NewAccessRepository(db, time.Minute)
}

// TestAccessRepository_List は、新しい順と、それぞれの絞り込みと、ほかの Route が混ざらないことを確かめる。host で、どの行かを見分ける。
func TestAccessRepository_List(test *testing.T) {
	repo := newRepository(test)
	cases := []struct {
		name  string
		input model.QueryInput
		want  []string
	}{
		{name: "全部", input: model.QueryInput{Limit: 10}, want: []string{"e", "d", "c", "b", "a"}},
		{name: "1 件多く返す", input: model.QueryInput{Limit: 2}, want: []string{"e", "d", "c"}},
		{name: "期間(始まりは含み、終わりは含まない)", input: model.QueryInput{Limit: 10, Since: "2026-12-25T00:00:00Z", Until: "2026-12-25T01:00:00Z"}, want: []string{"c", "b"}},
		{name: "番号の種類", input: model.QueryInput{Limit: 10, Status: "4xx"}, want: []string{"c", "b"}},
		{name: "番号", input: model.QueryInput{Limit: 10, Status: "404"}, want: []string{"b"}},
		{name: "パスの前方一致", input: model.QueryInput{Limit: 10, Path: "/api/"}, want: []string{"d", "a"}},
		{name: "% は文字として比べる", input: model.QueryInput{Limit: 10, Path: "/api%"}, want: []string{"b"}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := hosts(test, repo, testCase.input); !slices.Equal(got, testCase.want) {
				test.Errorf("%v のはずが %v でした", testCase.want, got)
			}
		})
	}
}

// hosts は、条件に合う行の host を並べて返す。
func hosts(test *testing.T, repo *AccessRepository, input model.QueryInput) []string {
	test.Helper()
	query, err := model.NewQuery(ownRoute, input)
	if err != nil {
		test.Fatal(err)
	}
	entries, err := repo.List(test.Context(), query)
	if err != nil {
		test.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Host)
	}
	return names
}

// TestAccessRepository_Pages は、同じ時刻の行をまたいでも、続きの読み込みで、抜けも重なりも無いことを確かめる。
func TestAccessRepository_Pages(test *testing.T) {
	repo := newRepository(test)
	var got []string
	for cursor, turn := "", 0; turn < 10; turn++ {
		query, err := model.NewQuery(ownRoute, model.QueryInput{Limit: 1, Cursor: cursor})
		if err != nil {
			test.Fatal(err)
		}
		entries, err := repo.List(test.Context(), query)
		if err != nil {
			test.Fatal(err)
		}
		page := model.NewPage(entries, 1)
		got = append(got, page.Items[0].Host)
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	if want := []string{"e", "d", "c", "b", "a"}; !slices.Equal(got, want) {
		test.Errorf("%v のはずが %v でした", want, got)
	}
}

// TestAccessRepository_CheckRoute は、無い Route を見分けることを確かめる。
func TestAccessRepository_CheckRoute(test *testing.T) {
	if err := newRepository(test).CheckRoute(test.Context(), otherRoute); !errors.Is(err, model.ErrRouteNotFound) {
		test.Errorf("ErrRouteNotFound のはずが %v でした", err)
	}
}

// TestAccessRepository_Timeout は、時間内に探せなければ、中の失敗ではなく、期間を狭めるよう伝えることを確かめる。
func TestAccessRepository_Timeout(test *testing.T) {
	repo := newRepository(test)
	repo.timeout = 50 * time.Millisecond
	// 表をふさいで、読み出しを待たせる(statement_timeout は、ロックを待つ時間も数える)
	holder := repo.db.Begin()
	defer holder.Rollback()
	if err := holder.Exec("LOCK TABLE access_logs IN ACCESS EXCLUSIVE MODE").Error; err != nil {
		test.Fatal(err)
	}
	_, err := repo.List(test.Context(), model.Query{RouteID: ownRoute, Limit: 1})
	var inputError *rule.InputError
	if !errors.As(err, &inputError) {
		test.Errorf("期間を狭めるよう伝えるはずが %v でした", err)
	}
}
