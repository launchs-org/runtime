//go:build dbtest

package repository

import (
	"testing"
	"time"
)

// TestWorkloadRepository_ListNames は、一覧を name で絞り、cursor と組み合わせても、続きが正しいことを確かめる。
func TestWorkloadRepository_ListNames(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 5)
	for index, name := range []string{"api", "db", "web"} {
		workload, record := fixture.build(test, tenant.ID(), name, time.Date(2026, 12, 23, 0, 0, index, 0, time.UTC))
		if err := fixture.repo.Create(test.Context(), workload, record); err != nil {
			test.Fatal(err)
		}
	}
	names := []string{"api", "web", "nothing"}
	first, err := fixture.repo.List(test.Context(), tenant.ID(), nil, 1, names)
	if err != nil || len(first) != 1 || first[0].Name() != "api" {
		test.Fatalf("api のはずが %v、%v でした", first, err)
	}
	cursor := first[0].Cursor()
	if rest, err := fixture.repo.List(test.Context(), tenant.ID(), &cursor, 5, names); err != nil || len(rest) != 1 || rest[0].Name() != "web" {
		test.Errorf("続きは web だけのはずが %v、%v でした", rest, err)
	}
}
