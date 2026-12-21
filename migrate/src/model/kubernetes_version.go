// Package model は migrate が持つ、1つの値の中で決まる規則(Kubernetes のバージョンの範囲)を持つ。
package model

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
)

// 動かせる Kubernetes のバージョン(メジャーは 1 だけ、マイナーは下限から上限まで)。
// 実行基盤のバージョンごとにコードで決める。Kubernetes が消した古い API を使って、
// 途中で動かなくなるのを防ぐため。環境変数では変えられない(dev-docs/architecture.md)。
const (
	supportedMajor    = 1
	supportedMinorMin = 32
	supportedMinorMax = 35
)

// Kubernetes のバージョンの確認で返すエラー。呼び出し元は errors.Is で見分ける。
var (
	// ErrInvalidKubernetesVersion はバージョンの文字列を読めないことを表す。
	ErrInvalidKubernetesVersion = errors.New("Kubernetes のバージョンを読めません")
	// ErrUnsupportedKubernetesVersion は動かせる範囲の外のバージョンであることを表す。
	ErrUnsupportedKubernetesVersion = errors.New("動かせる範囲の外の Kubernetes のバージョンです")
)

// gitVersionPattern は /version の gitVersion(v1.34.1+k3s1、v1.35.9-eks-abc など)の形。
// マイナーの後ろの文字(パッチ、k3s や eks の印)は見ないので、取らない。
var gitVersionPattern = regexp.MustCompile(`^v(\d+)\.(\d+)(?:\.\d+)?(?:[-+].*)?$`)

// KubernetesVersion は Kubernetes のバージョンのうち、範囲の判断に使うメジャーとマイナー。
type KubernetesVersion struct {
	major int
	minor int
}

// NewKubernetesVersion は /version の gitVersion から KubernetesVersion を作る。
// /version の major と minor の項目は "34+" のように数字でない文字が付くことがあるので、使わない。
func NewKubernetesVersion(gitVersion string) (KubernetesVersion, error) {
	matches := gitVersionPattern.FindStringSubmatch(gitVersion)
	if matches == nil {
		return KubernetesVersion{}, fmt.Errorf("%w: %q", ErrInvalidKubernetesVersion, gitVersion)
	}
	major, majorErr := strconv.Atoi(matches[1])
	minor, minorErr := strconv.Atoi(matches[2])
	if majorErr != nil || minorErr != nil {
		// 桁が大きすぎて整数にならない値。読めない値として扱う
		return KubernetesVersion{}, fmt.Errorf("%w: %q", ErrInvalidKubernetesVersion, gitVersion)
	}
	return KubernetesVersion{major: major, minor: minor}, nil
}

// CheckSupported は、動かせる範囲の中のバージョンかを確かめる。
// マイナーだけを見ると 2.33 が通ってしまうので、メジャーも確かめる。
func (version KubernetesVersion) CheckSupported() error {
	if version.major != supportedMajor || version.minor < supportedMinorMin || version.minor > supportedMinorMax {
		return fmt.Errorf("%w: %d.%d(動かせるのは %d.%d から %d.%d)",
			ErrUnsupportedKubernetesVersion, version.major, version.minor,
			supportedMajor, supportedMinorMin, supportedMajor, supportedMinorMax)
	}
	return nil
}
