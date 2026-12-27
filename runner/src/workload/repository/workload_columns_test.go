package repository

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// TestWorkloadRepository_WriteColumns は、保存で書く列が、workloadRow の列のうち、作るときに決まって変わらないもの(id など)を除いたすべてであることを確かめる。
// 列を足したのに、書く列に足し忘れる(restart_generation のように、変えても保存されない)ことを防ぐ。
func TestWorkloadRepository_WriteColumns(test *testing.T) {
	fixed := []string{"id", "tenant_id", "name", "type", "created_at", "pipeline_id", "step_index"}
	written := runnerWriteColumns()
	rowType := reflect.TypeFor[workloadRow]()
	for index := range rowType.NumField() {
		column := columnOf(rowType.Field(index))
		if slices.Contains(fixed, column) {
			if slices.Contains(written, column) {
				test.Errorf("%s は作るときに決まる列なので、更新で書かないはずです", column)
			}
			continue
		}
		if !slices.Contains(written, column) {
			test.Errorf("%s が書く列にありません。変えても保存されません", column)
		}
	}
	if !slices.Contains(written, "restart_generation") {
		test.Error("restart_generation は runner の列なので、書く列に入るはずです")
	}
}

// columnOf は、構造体のフィールドの gorm の列名を返す。
func columnOf(field reflect.StructField) string {
	for part := range strings.SplitSeq(field.Tag.Get("gorm"), ";") {
		if name, found := strings.CutPrefix(part, "column:"); found {
			return name
		}
	}
	return ""
}

// TestWorkloadRepository_ChooseSpecVersions は、Spec の一覧の切り方(件数、中身の大きさ、最低 1 件)を確かめる。
func TestWorkloadRepository_ChooseSpecVersions(test *testing.T) {
	sizes := []specSize{{Version: 5, ContentBytes: 400}, {Version: 4, ContentBytes: 400}, {Version: 3, ContentBytes: 400}, {Version: 2, ContentBytes: 10}}
	cases := []struct {
		name     string
		limit    int
		maxBytes int64
		want     []int
		wantMore bool
	}{
		{"大きさの上限の手前で切り、続きがある", 10, 1000, []int{5, 4}, true},
		{"ちょうど上限なら入れる", 10, 800, []int{5, 4}, true},
		{"件数の上限で切り、続きがある", 1, 1 << 20, []int{5}, true},
		{"最初の1件は、それだけで上限を超えていても返す", 10, 100, []int{5}, true},
		{"全部入れば、続きは無い", 10, 1 << 20, []int{5, 4, 3, 2}, false},
		{"空なら空", 10, 100, nil, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			input := sizes
			if testCase.want == nil {
				input = nil
			}
			got, more := chooseSpecVersions(input, testCase.limit, testCase.maxBytes)
			if !slices.Equal(got, testCase.want) || more != testCase.wantMore {
				test.Errorf("%v、%v のはずが %v、%v でした", testCase.want, testCase.wantMore, got, more)
			}
		})
	}
}
