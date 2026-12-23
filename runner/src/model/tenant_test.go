package model

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/shared/model"
)

// intPointer は、テストで値を指す整数のポインターを作る。
func intPointer(value int) *int { return &value }

// stringPointer は、テストで値を指す文字列のポインターを作る。
func stringPointer(value string) *string { return &value }

// TestTenantName_New は、name の長さと空白の扱いを確かめる。
func TestTenantName_New(test *testing.T) {
	cases := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{"1 文字は通る", "a", "a", false},
		{"255 文字は通る", strings.Repeat("あ", 255), strings.Repeat("あ", 255), false},
		{"前後の空白は削る", "  org-1  ", "org-1", false},
		{"空は断る", "", "", true},
		{"空白だけは断る", " \t ", "", true},
		{"NUL を含めば断る", "a\x00b", "", true},
		{"改行などの制御文字を含めば断る", "a\nb", "", true},
		{"256 文字は断る", strings.Repeat("あ", 256), "", true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			got, err := NewTenantName(testCase.input)
			var inputErr *rule.InputError
			if testCase.wantErr != errors.As(err, &inputErr) {
				test.Fatalf("エラーの有無が違います: %v", err)
			}
			if got.String() != testCase.want {
				test.Errorf("name が %q のはずが %q でした", testCase.want, got)
			}
		})
	}
}

// TestQuotaInput_Overlay は、省いた項目が土台の値のままになることと、範囲の確認を確かめる。
func TestQuotaInput_Overlay(test *testing.T) {
	base := model.Quota{CPUMillis: 2000, MemoryMiB: 4096, EphemeralStorageMiB: 10240, VolumeGiB: 50, Workloads: 10}
	test.Run("省いた項目は土台の値になり、指定した項目は変わる", func(test *testing.T) {
		got, err := QuotaInput{CPUMillis: intPointer(500), Workloads: intPointer(0)}.Overlay(base)
		if err != nil {
			test.Fatal(err)
		}
		want := model.Quota{CPUMillis: 500, MemoryMiB: 4096, EphemeralStorageMiB: 10240, VolumeGiB: 50, Workloads: 0}
		if got != want {
			test.Errorf("%+v のはずが %+v でした", want, got)
		}
	})
	test.Run("負の値と int32 を超える値は、項目名つきで断る", func(test *testing.T) {
		_, err := QuotaInput{CPUMillis: intPointer(-1), MemoryMiB: intPointer(2147483648), VolumeGiB: intPointer(2147483647)}.Overlay(base)
		var inputErr *rule.InputError
		if !errors.As(err, &inputErr) || len(inputErr.Problems) != 2 {
			test.Fatalf("2 項目の不正のはずが %v でした", err)
		}
		if inputErr.Problems[0].Field != "quota.cpu_millis" || inputErr.Problems[1].Field != "quota.memory_mib" {
			test.Errorf("項目名が違います: %+v", inputErr.Problems)
		}
		if inputErr.Error() == "" {
			test.Error("エラーの文が空です")
		}
	})
	test.Run("何も送られていなければ空", func(test *testing.T) {
		if !(QuotaInput{}).IsEmpty() || (QuotaInput{Workloads: intPointer(1)}).IsEmpty() {
			test.Error("IsEmpty の判定が違います")
		}
	})
}

// TestTenantID_New は、ID が UUID v7 で、続けて作ると必ず昇順になることと、namespace が t- + ID になることを確かめる。
// UUID の作り手は、同じプロセスの中で順序を保証するので、時間を空けずに確かめられる。
func TestTenantID_New(test *testing.T) {
	var previous model.TenantID
	for range 50 {
		id, err := NewTenantID()
		if err != nil {
			test.Fatal(err)
		}
		if id.String()[14] != '7' {
			test.Fatalf("UUID v7 のはずが %s でした", id)
		}
		if id <= previous {
			test.Fatalf("作った順に昇順のはずが %s の後に %s でした", previous, id)
		}
		if id.Namespace() != "t-"+id.String() {
			test.Fatalf("namespace が t- + ID のはずが %s でした", id.Namespace())
		}
		previous = id
	}
	if _, err := rule.ParseTenantID("not-a-uuid"); !errors.Is(err, rule.ErrTenantNotFound) {
		test.Errorf("UUID でなければ rule.ErrTenantNotFound のはずが %v でした", err)
	}
}

// TestTenant_Status は、削除の受け付けと status から、API の状態が決まることを確かめる。
func TestTenant_Status(test *testing.T) {
	now := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		delete *time.Time
		status *string
		want   TenantStatus
	}{
		{"status が NULL なら creating", nil, nil, TenantCreating},
		{"status が ready なら ready", nil, stringPointer("ready"), TenantReady},
		{"status が creating なら creating", nil, stringPointer("creating"), TenantCreating},
		{"削除の受け付けがあれば、status が ready でも deleting", &now, stringPointer("ready"), TenantDeleting},
		{"削除の受け付けがあれば、status が NULL でも deleting", &now, nil, TenantDeleting},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			tenant := RestoreTenant(TenantRecord{DeleteRequestedAt: testCase.delete, Status: testCase.status})
			if got := tenant.Status(); got != testCase.want {
				test.Errorf("%s のはずが %s でした", testCase.want, got)
			}
		})
	}
}

// newTestTenant は、変更のテストに使う Tenant を作る。
func newTestTenant(test *testing.T) Tenant {
	test.Helper()
	name, err := NewTenantName("org-1")
	if err != nil {
		test.Fatal(err)
	}
	quota := model.Quota{CPUMillis: 2000, MemoryMiB: 4096, EphemeralStorageMiB: 10240, VolumeGiB: 50, Workloads: 10}
	return NewTenant("id-1", name, quota, time.Date(2026, 12, 22, 1, 2, 3, 123456789, time.UTC))
}

// TestTenant_New は、作った Tenant の中身を確かめる。
func TestTenant_New(test *testing.T) {
	tenant := newTestTenant(test)
	record := tenant.Record()
	if record.Status != nil || record.Reason != nil || record.DeleteRequestedAt != nil {
		test.Error("status、reason、削除の受け付けは NULL のはずです(watcher の列を書かない)")
	}
	if record.CreatedAt.Nanosecond()%1000 != 0 {
		test.Errorf("時刻はマイクロ秒にそろえるはずが %v でした", record.CreatedAt)
	}
	if tenant.Status() != TenantCreating || tenant.Name() != "org-1" || tenant.ID() != "id-1" ||
		tenant.Quota().Workloads != 10 || tenant.Reason() != nil || !tenant.CreatedAt().Equal(record.CreatedAt) {
		test.Errorf("読み出しの値が違います: %+v", record)
	}
}

// TestTenant_Apply は、変更の適用を確かめる。
func TestTenant_Apply(test *testing.T) {
	later := time.Date(2026, 12, 22, 2, 0, 0, 0, time.UTC)
	test.Run("送った項目だけが変わり、送らなかった項目は変わらない", func(test *testing.T) {
		tenant := newTestTenant(test)
		if err := tenant.Apply(TenantChange{Quota: QuotaInput{MemoryMiB: intPointer(1024)}}, later); err != nil {
			test.Fatal(err)
		}
		if tenant.Name() != "org-1" || tenant.Quota().MemoryMiB != 1024 || tenant.Quota().CPUMillis != 2000 {
			test.Errorf("memory だけが変わるはずが %+v でした", tenant.Record())
		}
		if !tenant.Record().UpdatedAt.Equal(later) {
			test.Error("updated_at が進むはずです")
		}
	})
	test.Run("name を変えられる", func(test *testing.T) {
		tenant := newTestTenant(test)
		if err := tenant.Apply(TenantChange{Name: stringPointer(" new ")}, later); err != nil || tenant.Name() != "new" {
			test.Errorf("name が new になるはずが %v、%q でした", err, tenant.Name())
		}
	})
	test.Run("不正な値で断ったときは、何も変わらない", func(test *testing.T) {
		tenant := newTestTenant(test)
		before := tenant.Record()
		err := tenant.Apply(TenantChange{Name: stringPointer("ok"), Quota: QuotaInput{CPUMillis: intPointer(-5)}}, later)
		var inputErr *rule.InputError
		if !errors.As(err, &inputErr) || tenant.Record() != before {
			test.Errorf("断って、何も変えないはずが %v、%+v でした", err, tenant.Record())
		}
	})
	test.Run("name が不正なら断る", func(test *testing.T) {
		tenant := newTestTenant(test)
		var inputErr *rule.InputError
		if err := tenant.Apply(TenantChange{Name: stringPointer("  ")}, later); !errors.As(err, &inputErr) {
			test.Errorf("rule.InputError のはずが %v でした", err)
		}
	})
	test.Run("何も送らなければ断る", func(test *testing.T) {
		tenant := newTestTenant(test)
		var inputErr *rule.InputError
		if err := tenant.Apply(TenantChange{}, later); !errors.As(err, &inputErr) {
			test.Errorf("rule.InputError のはずが %v でした", err)
		}
	})
	test.Run("削除中は変えられない", func(test *testing.T) {
		tenant := newTestTenant(test)
		tenant.RequestDelete(later)
		if err := tenant.Apply(TenantChange{Name: stringPointer("x")}, later); !errors.Is(err, rule.ErrTenantDeleting) {
			test.Errorf("rule.ErrTenantDeleting のはずが %v でした", err)
		}
	})
}

// TestTenant_RequestDelete は、削除の受け付けが2回目で変わらないことを確かめる。
func TestTenant_RequestDelete(test *testing.T) {
	tenant := newTestTenant(test)
	first := time.Date(2026, 12, 22, 2, 0, 0, 0, time.UTC)
	tenant.RequestDelete(first)
	tenant.RequestDelete(first.Add(time.Hour))
	if tenant.Status() != TenantDeleting || !tenant.Record().DeleteRequestedAt.Equal(first) {
		test.Errorf("最初の時刻が残るはずが %v でした", tenant.Record().DeleteRequestedAt)
	}
}

// TestTenantCursor_Decode は、cursor が元に戻ることと、壊れた文字列を断ることを確かめる。
func TestTenantCursor_Decode(test *testing.T) {
	tenant := newTestTenant(test)
	id, err := NewTenantID()
	if err != nil {
		test.Fatal(err)
	}
	original := TenantCursor{CreatedAt: tenant.CreatedAt(), ID: id}
	got, err := DecodeTenantCursor(original.Encode())
	if err != nil || !got.CreatedAt.Equal(original.CreatedAt) || got.ID != original.ID {
		test.Errorf("元に戻るはずが %+v、%v でした", got, err)
	}
	if tenant.Cursor().ID != "id-1" {
		test.Error("Tenant の cursor は自分の ID を指すはずです")
	}
	for _, broken := range []string{"", "!!!", "YWJj", "MSwx", "MSw"} {
		if _, err := DecodeTenantCursor(broken); !errors.Is(err, rule.ErrInvalidCursor) {
			test.Errorf("%q は rule.ErrInvalidCursor のはずが %v でした", broken, err)
		}
	}
}

// TestTenantCursor_Range は、時刻が範囲の外(負、西暦 10000 年以降)の cursor を断ることを確かめる。
// 範囲の外の時刻を DB に渡すと問い合わせが失敗して 500 になるので、400 にする。
func TestTenantCursor_Range(test *testing.T) {
	id := "0190a1b2-0000-7000-8000-000000000003"
	for micros, valid := range map[int64]bool{0: true, -1: false, 253402300799999999: true, 253402300800000000: false} {
		raw := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d,%s", micros, id)))
		if _, err := DecodeTenantCursor(raw); (err == nil) != valid {
			test.Errorf("時刻 %d が通るかが %v のはずが %v でした", micros, valid, err)
		}
	}
}

// TestTenant_CheckAcceptsWorkloads は、削除中の Tenant だけが Workload の作成を受け付けないことを確かめる。
func TestTenant_CheckAcceptsWorkloads(test *testing.T) {
	deleted := testNow()
	if err := RestoreTenant(TenantRecord{}).CheckAcceptsWorkloads(); err != nil {
		test.Errorf("通常の Tenant は受け付けるはずが %v でした", err)
	}
	if err := RestoreTenant(TenantRecord{DeleteRequestedAt: &deleted}).CheckAcceptsWorkloads(); !errors.Is(err, rule.ErrTenantDeleting) {
		test.Errorf("削除中は rule.ErrTenantDeleting のはずが %v でした", err)
	}
}
