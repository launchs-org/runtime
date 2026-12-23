package model

import (
	"errors"
	"strings"
	"testing"
)

// TestClusterDomain_New は、DNS の名前の形だけを受け付けることを確かめる。
func TestClusterDomain_New(test *testing.T) {
	cases := []struct {
		name    string
		raw     string
		wantErr error
	}{
		{"既定の値", "cluster.local", nil},
		{"変えた値", "test-cluster.local", nil},
		{"空", "", ErrInvalidClusterDomain},
		{"前に点", ".cluster.local", ErrInvalidClusterDomain},
		{"後ろに点", "cluster.local.", ErrInvalidClusterDomain},
		{"大文字", "Cluster.local", ErrInvalidClusterDomain},
		{"長すぎる", strings.Repeat("a.", 127) + "a", ErrInvalidClusterDomain},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if _, err := NewClusterDomain(testCase.raw); !errors.Is(err, testCase.wantErr) {
				test.Errorf("%v のはずが %v でした", testCase.wantErr, err)
			}
		})
	}
}
