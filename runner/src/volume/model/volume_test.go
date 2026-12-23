package model

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
)

// maxGiB は、テストの容量の上限。
const maxGiB = 100

// intPtr は、値へのポインターを返す。
func intPtr(value int) *int { return &value }

// TestVolume_New は、name と容量の端を確かめる。
func TestVolume_New(test *testing.T) {
	cases := []struct {
		name  string
		input VolumeInput
		field string
	}{
		{"下の端", VolumeInput{Name: "data", SizeGiB: intPtr(1)}, ""},
		{"上の端", VolumeInput{Name: "data", SizeGiB: intPtr(100), Shared: true}, ""},
		{"容量が無い", VolumeInput{Name: "data"}, "size_gib"},
		{"容量が 0", VolumeInput{Name: "data", SizeGiB: intPtr(0)}, "size_gib"},
		{"容量が上限超え", VolumeInput{Name: "data", SizeGiB: intPtr(101)}, "size_gib"},
		{"name の誤り", VolumeInput{Name: "Data", SizeGiB: intPtr(1)}, "name"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			volume, err := NewVolume("v-1", "t-1", testCase.input, maxGiB, time.Unix(1, 0))
			if testCase.field != "" {
				if !slices.Contains(problemFields(err), testCase.field) {
					test.Errorf("%s が断られるはずが %v でした", testCase.field, err)
				}
				return
			}
			if err != nil || volume.Status() != VolumeCreating || volume.Record().Shared != testCase.input.Shared {
				test.Errorf("creating の Volume のはずが %+v、%v でした", volume.Record(), err)
			}
		})
	}
}

// TestVolume_Status は、watcher の列と削除の受け付けから状態を決めることを確かめる。
func TestVolume_Status(test *testing.T) {
	text := func(value string) *string { return &value }
	now := time.Unix(1, 0)
	cases := []struct {
		name   string
		record VolumeRecord
		want   VolumeStatus
	}{
		{"まだ見ていない", VolumeRecord{SizeGiB: 2}, VolumeCreating},
		{"ready", VolumeRecord{SizeGiB: 2, Status: text("ready"), ObservedSizeGiB: intPtr(2)}, VolumeReady},
		{"増やした直後は resizing", VolumeRecord{SizeGiB: 3, Status: text("ready"), ObservedSizeGiB: intPtr(2)}, VolumeResizing},
		{"削除中", VolumeRecord{DeleteRequestedAt: &now, Status: text("ready")}, VolumeDeleting},
		{"Tenant の削除中", VolumeRecord{TenantDeleting: true}, VolumeDeleting},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := RestoreVolume(testCase.record).Status(); got != testCase.want {
				test.Errorf("%s のはずが %s でした", testCase.want, got)
			}
		})
	}
}

// TestVolume_Resize は、増やすだけであること、上限、途中の変更、削除中を確かめる。
func TestVolume_Resize(test *testing.T) {
	ready := "ready"
	now := time.Unix(100, 0)
	budget := VolumeBudget{QuotaGiB: 20, OtherGiB: 10}
	base := VolumeRecord{SizeGiB: 5, Status: &ready, ObservedSizeGiB: intPtr(5)}
	cases := []struct {
		name   string
		change func(record *VolumeRecord)
		size   *int
		want   error
		field  string
		result int
	}{
		{name: "上限ちょうどまで増やせる", size: intPtr(10), result: 10},
		{name: "上限を超える", size: intPtr(11), want: ErrVolumeQuotaExceeded, result: 5},
		{name: "同じ値は何もしない", size: intPtr(5), result: 5},
		{name: "減らせない", size: intPtr(4), field: "size_gib", result: 5},
		{name: "省略", field: "size_gib", result: 5},
		{name: "増やしている途中", change: func(record *VolumeRecord) { record.ObservedSizeGiB = intPtr(4) }, size: intPtr(6), want: ErrVolumeResizing, result: 5},
		{name: "削除中", change: func(record *VolumeRecord) { record.DeleteRequestedAt = &now }, size: intPtr(6), want: ErrVolumeDeleting, result: 5},
		{name: "Tenant の削除中", change: func(record *VolumeRecord) { record.TenantDeleting = true }, size: intPtr(6), want: rule.ErrTenantDeleting, result: 5},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			record := base
			if testCase.change != nil {
				testCase.change(&record)
			}
			volume := RestoreVolume(record)
			err := volume.Resize(testCase.size, budget, maxGiB, now)
			switch {
			case testCase.field != "":
				if !slices.Contains(problemFields(err), testCase.field) {
					test.Errorf("%s が断られるはずが %v でした", testCase.field, err)
				}
			case !errors.Is(err, testCase.want):
				test.Errorf("%v のはずが %v でした", testCase.want, err)
			}
			if volume.Record().SizeGiB != testCase.result {
				test.Errorf("容量が %d のはずが %d でした", testCase.result, volume.Record().SizeGiB)
			}
		})
	}
}

// TestVolumeCursor_Decode は、cursor が元に戻ることと、壊れた cursor を断ることを確かめる。
func TestVolumeCursor_Decode(test *testing.T) {
	id, err := NewVolumeID()
	if err != nil {
		test.Fatal(err)
	}
	cursor := VolumeCursor{CreatedAt: time.Unix(5, 0).UTC(), ID: id}
	got, err := DecodeVolumeCursor(cursor.Encode())
	if err != nil || got.ID != id || !got.CreatedAt.Equal(cursor.CreatedAt) {
		test.Fatalf("元に戻るはずが %+v、%v でした", got, err)
	}
	for _, raw := range []string{"x", rule.EncodeCursor(time.Unix(1, 0), "not-uuid")} {
		if _, err := DecodeVolumeCursor(raw); !errors.Is(err, rule.ErrInvalidCursor) {
			test.Errorf("rule.ErrInvalidCursor のはずが %v でした", err)
		}
	}
}

// problemFields は、InputError の項目の場所を集める。InputError でなければ nil。
func problemFields(err error) []string {
	var inputErr *rule.InputError
	if !errors.As(err, &inputErr) {
		return nil
	}
	fields := make([]string, 0, len(inputErr.Problems))
	for _, problem := range inputErr.Problems {
		fields = append(fields, problem.Field)
	}
	return fields
}
