package model

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// maxMounts は、1つの Spec の mounts の最大の数。
const maxMounts = 10

var (
	// ErrMountVolumeMissing は、マウントする Volume が無いか削除中なことを表す(API では 409 volume_not_found)。
	ErrMountVolumeMissing = errors.New("マウントする Volume がありません")
	// ErrVolumeInUse は、専有の Volume を他の Workload が使っているか、使われている Volume を消そうとしたことを表す
	// (API では 409 volume_in_use)。
	ErrVolumeInUse = errors.New("Volume は使われています")
	// ErrDedicatedVolumeCount は、専有の Volume を使うのに台数が 2 以上なことを表す(API では 409 dedicated_volume_count)。
	ErrDedicatedVolumeCount = errors.New("専有の Volume を使う Workload の count は 1 までです")
)

// MountInput は、API で受け取った mounts の1項目。
type MountInput struct {
	Volume   string
	Path     string
	ReadOnly bool
}

// Mount は、Volume をコンテナのどこに置くか。
type Mount struct {
	volume   string
	path     string
	readOnly bool
}

// Volume は、Volume の name を返す。
func (mount Mount) Volume() string { return mount.volume }

// Path は、コンテナの中の path を返す。
func (mount Mount) Path() string { return mount.path }

// ReadOnly は、読み取り専用かを返す。
func (mount Mount) ReadOnly() bool { return mount.readOnly }

// newMounts は、mounts を確かめて作る。path の決まりは files と同じで、files との重なりは断る。
// mounts どうしは、同じ path だけを断り、入れ子は許す(/home/project の中の /home/project/data に、別の Volume をつなげる)。
func newMounts(list *problemList, prefix string, inputs []MountInput, files []File) []Mount {
	if len(inputs) > maxMounts {
		list.Add(prefix, fmt.Sprintf("%d 個までにしてください", maxMounts))
		return nil
	}
	mounts := make([]Mount, 0, len(inputs))
	for index, input := range inputs {
		field := fmt.Sprintf("%s[%d]", prefix, index)
		valid := true
		if message := rule.Name(input.Volume); message != "" {
			list.Add(field+".volume", message)
			valid = false
		}
		if message := filePathProblem(input.Path); message != "" {
			list.Add(field+".path", message)
			valid = false
		} else if conflict := findMountConflict(files, mounts, input); conflict != "" {
			list.Add(field+".path", conflict)
			valid = false
		}
		if valid {
			mounts = append(mounts, Mount{volume: input.Volume, path: input.Path, readOnly: input.ReadOnly})
		}
	}
	return mounts
}

// findMountConflict は、つなぎ先が、files か、他の mount とぶつかる理由を返す。ぶつからなければ空。
// 読み取り専用のつなぎ先の中には置けない(中にディレクトリが無いと作れず、コンテナが起動できないため)。
func findMountConflict(files []File, mounts []Mount, candidate MountInput) string {
	for _, mount := range mounts {
		switch {
		case mount.path == candidate.Path:
			return "同じ path の指定があります"
		case mount.readOnly && strings.HasPrefix(candidate.Path, mount.path+"/"):
			return mount.path + " は読み取り専用なので、中には置けません"
		case candidate.ReadOnly && strings.HasPrefix(mount.path, candidate.Path+"/"):
			return "読み取り専用にすると、中の " + mount.path + " をつなげられません"
		}
	}
	return findPathConflict(files, candidate.Path)
}

// Mounts は mounts の一覧を返す。
func (spec Spec) Mounts() []Mount { return spec.mounts }

// MountRecords は、mounts を DB の形にする。
func (spec Spec) MountRecords() []sharedmodel.MountRecord {
	var records []sharedmodel.MountRecord
	for _, mount := range spec.mounts {
		records = append(records, sharedmodel.MountRecord{Volume: mount.volume, Path: mount.path, ReadOnly: mount.readOnly})
	}
	return records
}

// restoreMounts は、DB の形を mounts に戻す。
func restoreMounts(records []sharedmodel.MountRecord) []Mount {
	var mounts []Mount
	for _, record := range records {
		mounts = append(mounts, Mount{volume: record.Volume, path: record.Path, readOnly: record.ReadOnly})
	}
	return mounts
}

// sameMounts は、並び順を無視して、同じ mounts かを返す。
func sameMounts(left, right []Mount) bool {
	sorted := func(mounts []Mount) []Mount {
		return slices.SortedFunc(slices.Values(mounts), func(first, second Mount) int { return cmp.Compare(first.path, second.path) })
	}
	return slices.Equal(sorted(left), sorted(right))
}

// MountedVolume は、マウントしようとしている Volume の、今の様子。
type MountedVolume struct {
	Shared      bool
	Deleting    bool
	UsedByOther bool // 他の Workload(今の版。終わった job と、同じパイプラインの step を除く)が使っている
	// OtherWorkspace は、ほかのパイプラインの workspace であること。共有の有無や使用中かに関わらず、指せない
	OtherWorkspace bool
}

// CheckMounts は、mounts を持つ Workload にしてよいかを確かめる。volumes は name ごとの様子で、無い name は含まれない。
// count は台数(job は nil)。専有の Volume は、1つの Workload の 1 台だけが使える(2台が同時に同じディスクに書かないため)。
func CheckMounts(mounts []sharedmodel.MountRecord, volumes map[string]MountedVolume, count *int) error {
	for _, mount := range mounts {
		volume, found := volumes[mount.Volume]
		switch {
		case !found || volume.Deleting:
			return fmt.Errorf("%s: %w", mount.Volume, ErrMountVolumeMissing)
		case volume.OtherWorkspace:
			return fmt.Errorf("%s: %w", mount.Volume, ErrVolumeInUse)
		case volume.Shared:
		case volume.UsedByOther:
			return fmt.Errorf("%s: %w", mount.Volume, ErrVolumeInUse)
		case count != nil && *count > 1:
			return fmt.Errorf("%s: %w", mount.Volume, ErrDedicatedVolumeCount)
		}
	}
	return nil
}
