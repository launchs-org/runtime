package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeVolumes は、メモリの中の VolumeStore。
type fakeVolumes struct {
	volumes []model.Volume
	err     error
}

// Create は足す。
func (fake *fakeVolumes) Create(_ context.Context, volume model.Volume) error {
	fake.volumes = append(fake.volumes, volume)
	return fake.err
}

// Get は先頭を返す。
func (fake *fakeVolumes) Get(context.Context, sharedmodel.VolumeID) (model.Volume, error) {
	if fake.err != nil {
		return model.Volume{}, fake.err
	}
	return fake.volumes[0], nil
}

// List は limit 件まで返す。
func (fake *fakeVolumes) List(_ context.Context, _ sharedmodel.TenantID, _ *model.VolumeCursor, limit int) ([]model.Volume, error) {
	return fake.volumes[:min(limit, len(fake.volumes))], fake.err
}

// Update は先頭に change を適用する。
func (fake *fakeVolumes) Update(_ context.Context, _ sharedmodel.VolumeID, change func(volume *model.Volume, budget model.VolumeBudget) error) (model.Volume, error) {
	if fake.err != nil {
		return model.Volume{}, fake.err
	}
	volume := fake.volumes[0]
	if err := change(&volume, model.VolumeBudget{QuotaGiB: 50}); err != nil {
		return model.Volume{}, err
	}
	fake.volumes[0] = volume
	return volume, nil
}

// TestVolumeService_Operations は、作成、取得、一覧の区切り、容量の変更、削除を確かめる。
func TestVolumeService_Operations(test *testing.T) {
	fake := &fakeVolumes{}
	svc := NewVolumeService(fake, model.NewVolumeID, func() time.Time { return time.Unix(10, 0) }, model.Limits{MaxVolumeGiB: 100})
	size := 5
	for _, name := range []string{"one", "two"} {
		if _, err := svc.Create(test.Context(), "t-1", model.VolumeInput{Name: name, SizeGiB: &size}); err != nil {
			test.Fatal(err)
		}
	}
	page, err := svc.List(test.Context(), "t-1", 1, "")
	if err != nil || len(page.Items) != 1 || page.NextCursor == "" {
		test.Fatalf("1件で続きありのはずが %+v、%v でした", page, err)
	}
	if page, err = svc.List(test.Context(), "t-1", 5, page.NextCursor); err != nil || page.NextCursor != "" {
		test.Fatalf("続き無しのはずが %+v、%v でした", page, err)
	}
	size = 6
	if volume, err := svc.Resize(test.Context(), "v", &size); err != nil || volume.Record().SizeGiB != 6 {
		test.Fatalf("6 に増えるはずが %v でした", err)
	}
	if volume, err := svc.Delete(test.Context(), "v"); err != nil || volume.Status() != model.VolumeDeleting {
		test.Fatalf("deleting のはずが %v でした", err)
	}
	if _, err := svc.Get(test.Context(), "v"); err != nil {
		test.Fatal(err)
	}
}

// TestVolumeService_Errors は、入力の誤りと、保存の失敗がそのまま返ることを確かめる。
func TestVolumeService_Errors(test *testing.T) {
	failure := errors.New("DB の失敗")
	fake := &fakeVolumes{err: failure}
	svc := NewVolumeService(fake, model.NewVolumeID, time.Now, model.Limits{MaxVolumeGiB: 100})
	size := 1
	checks := map[string]func() error{
		"作成": func() error {
			_, err := svc.Create(test.Context(), "t", model.VolumeInput{Name: "a", SizeGiB: &size})
			return err
		},
		"取得": func() error { _, err := svc.Get(test.Context(), "v"); return err },
		"一覧": func() error { _, err := svc.List(test.Context(), "t", 1, ""); return err },
		"変更": func() error { _, err := svc.Resize(test.Context(), "v", &size); return err },
		"削除": func() error { _, err := svc.Delete(test.Context(), "v"); return err },
	}
	for name, check := range checks {
		if err := check(); !errors.Is(err, failure) {
			test.Errorf("%s は DB の失敗のはずが %v でした", name, err)
		}
	}
	for name, err := range map[string]error{
		"limit":  func() error { _, err := svc.List(test.Context(), "t", 0, ""); return err }(),
		"cursor": func() error { _, err := svc.List(test.Context(), "t", 1, "x"); return err }(),
		"入力":     func() error { _, err := svc.Create(test.Context(), "t", model.VolumeInput{}); return err }(),
	} {
		if err == nil {
			test.Errorf("%s の誤りは断るはずです", name)
		}
	}
}
