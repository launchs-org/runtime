package model

import (
	"errors"
	"testing"

	sharedmodel "github.com/launchs-org/shared/model"
)

// TestSpec_Mounts は、mounts の path と name の決まり、個数、files との重なりを確かめる。
func TestSpec_Mounts(test *testing.T) {
	mount := func(volume, path string) MountInput { return MountInput{Volume: volume, Path: path} }
	many := make([]MountInput, 11)
	for index := range many {
		many[index] = mount("data", "/m/"+string(rune('a'+index)))
	}
	cases := []struct {
		name  string
		spec  SpecInput
		field string // 空なら通る
	}{
		{"同じ Volume を2か所", SpecInput{Mounts: []MountInput{mount("data", "/a"), mount("data", "/b")}}, ""},
		{"name の誤り", SpecInput{Mounts: []MountInput{mount("Data", "/a")}}, "mounts[0].volume"},
		{"相対パス", SpecInput{Mounts: []MountInput{mount("data", "a")}}, "mounts[0].path"},
		{"/ そのもの", SpecInput{Mounts: []MountInput{mount("data", "/")}}, "mounts[0].path"},
		{"..", SpecInput{Mounts: []MountInput{mount("data", "/a/../b")}}, "mounts[0].path"},
		{"同じ path", SpecInput{Mounts: []MountInput{mount("data", "/a"), mount("logs", "/a")}}, "mounts[1].path"},
		{"mount の中に mount", SpecInput{Mounts: []MountInput{mount("data", "/a"), mount("logs", "/a/b")}}, ""},
		{"親を後から指定", SpecInput{Mounts: []MountInput{mount("logs", "/a/b"), mount("data", "/a")}}, ""},
		{"読み取り専用の中に mount", SpecInput{Mounts: []MountInput{{Volume: "data", Path: "/a", ReadOnly: true}, mount("logs", "/a/b")}}, "mounts[1].path"},
		{"中にあるのに親を読み取り専用", SpecInput{Mounts: []MountInput{mount("logs", "/a/b"), {Volume: "data", Path: "/a", ReadOnly: true}}}, "mounts[1].path"},
		{"中だけ読み取り専用", SpecInput{Mounts: []MountInput{mount("data", "/a"), {Volume: "logs", Path: "/a/b", ReadOnly: true}}}, ""},
		{"files の下に mount", SpecInput{Files: []FileInput{{Path: "/a", Content: plain("x")}}, Mounts: []MountInput{mount("data", "/a/b")}}, "mounts[0].path"},
		{"files と重なる", SpecInput{Files: []FileInput{{Path: "/a/conf", Content: plain("x")}}, Mounts: []MountInput{mount("data", "/a")}}, "mounts[0].path"},
		{"11 個", SpecInput{Mounts: many}, "mounts"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			testCase.spec.Image = "nginx:1"
			spec, err := NewSpec("", testCase.spec, testLimits())
			if testCase.field != "" {
				if !hasField(problemFields(err), testCase.field) {
					test.Errorf("%s が断られるはずが %v でした", testCase.field, err)
				}
				return
			}
			if err != nil || len(spec.Mounts()) != len(testCase.spec.Mounts) {
				test.Errorf("通るはずが %v でした", err)
			}
		})
	}
}

// TestMount_Check は、無い Volume、専有の使用中、台数の決まりを確かめる。共有はどれも断らない。
func TestMount_Check(test *testing.T) {
	mounts := []sharedmodel.MountRecord{{Volume: "data", Path: "/a"}}
	cases := []struct {
		name   string
		volume *MountedVolume
		count  *int
		want   error
	}{
		{"使える", &MountedVolume{}, intPtr(1), nil},
		{"job は台数が無い", &MountedVolume{}, nil, nil},
		{"0 台", &MountedVolume{}, intPtr(0), nil},
		{"無い", nil, intPtr(1), ErrMountVolumeMissing},
		{"削除中", &MountedVolume{Deleting: true, Shared: true}, intPtr(1), ErrMountVolumeMissing},
		{"他が使っている", &MountedVolume{UsedByOther: true}, intPtr(1), ErrVolumeInUse},
		{"専有で 2 台", &MountedVolume{}, intPtr(2), ErrDedicatedVolumeCount},
		{"共有は他が使っていても 3 台でもよい", &MountedVolume{Shared: true, UsedByOther: true}, intPtr(3), nil},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			volumes := map[string]MountedVolume{}
			if testCase.volume != nil {
				volumes["data"] = *testCase.volume
			}
			if err := CheckMounts(mounts, volumes, testCase.count); !errors.Is(err, testCase.want) {
				test.Errorf("%v のはずが %v でした", testCase.want, err)
			}
		})
	}
}
