package model

import (
	"errors"
	"strings"
	"testing"
)

func TestKubernetesVersion_New(test *testing.T) {
	cases := []struct {
		name       string
		gitVersion string
		wantMinor  int
		wantErr    error
	}{
		{"k3s の形(v1.34.1+k3s1)を読める", "v1.34.1+k3s1", 34, nil},
		{"パッチだけの形(v1.32.0)を読める", "v1.32.0", 32, nil},
		{"EKS の形(v1.35.9-eks-abc)を読める", "v1.35.9-eks-abc", 35, nil},
		{"先頭の v が無いものは断る", "1.34.1", 0, ErrInvalidKubernetesVersion},
		{"空は断る", "", 0, ErrInvalidKubernetesVersion},
		{"マイナーが無いもの(v1)は断る", "v1", 0, ErrInvalidKubernetesVersion},
		{"数字でないもの(vx.y.z)は断る", "vx.y.z", 0, ErrInvalidKubernetesVersion},
		{"マイナーが数字でないもの(v1.x.0)は断る", "v1.x.0", 0, ErrInvalidKubernetesVersion},
		{"整数に入らない桁のものは断る", "v1.99999999999999999999.0", 0, ErrInvalidKubernetesVersion},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			version, err := NewKubernetesVersion(testCase.gitVersion)
			if !errors.Is(err, testCase.wantErr) {
				test.Fatalf("エラーが %v のはずが %v でした", testCase.wantErr, err)
			}
			if err == nil && version.minor != testCase.wantMinor {
				test.Errorf("マイナーが %d のはずが %d でした", testCase.wantMinor, version.minor)
			}
		})
	}
}

func TestKubernetesVersion_CheckSupported(test *testing.T) {
	cases := []struct {
		name       string
		gitVersion string
		wantErr    error
	}{
		{"下限の 1.32 は通る", "v1.32.0", nil},
		{"上限の 1.36 は通る", "v1.36.9", nil},
		{"検証用の k3s の形(v1.36.3+k3s1)は通る", "v1.36.3+k3s1", nil},
		{"下限の1つ下の 1.31 は断る", "v1.31.9", ErrUnsupportedKubernetesVersion},
		{"上限の1つ上の 1.37 は断る", "v1.37.0", ErrUnsupportedKubernetesVersion},
		{"メジャーが 2 のもの(v2.33.0)は断る", "v2.33.0", ErrUnsupportedKubernetesVersion},
		{"メジャーが 0 のもの(v0.33.0)は断る", "v0.33.0", ErrUnsupportedKubernetesVersion},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			version, err := NewKubernetesVersion(testCase.gitVersion)
			if err != nil {
				test.Fatal(err)
			}
			if err := version.CheckSupported(); !errors.Is(err, testCase.wantErr) {
				test.Errorf("エラーが %v のはずが %v でした", testCase.wantErr, err)
			}
		})
	}
}

func TestKubernetesVersion_ErrorMessage(test *testing.T) {
	test.Run("読めなかった値がエラーの文に入る", func(test *testing.T) {
		_, err := NewKubernetesVersion("まちがい")
		if err == nil || !strings.Contains(err.Error(), "まちがい") {
			test.Errorf("読めなかった値が文に入るはずが %v でした", err)
		}
	})
	test.Run("範囲がエラーの文に入る", func(test *testing.T) {
		version, err := NewKubernetesVersion("v1.31.0")
		if err != nil {
			test.Fatal(err)
		}
		err = version.CheckSupported()
		if err == nil || !strings.Contains(err.Error(), "1.32") || !strings.Contains(err.Error(), "1.36") {
			test.Errorf("範囲が文に入るはずが %v でした", err)
		}
	})
}
