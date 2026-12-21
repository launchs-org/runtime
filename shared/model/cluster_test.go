package model

import (
	"errors"
	"testing"
	"time"
)

func TestCluster_New(test *testing.T) {
	cases := []struct {
		name    string
		uid     string
		wantErr bool
	}{
		{name: "ID があれば作れる", uid: "3f1c0c1e-0000-4000-8000-000000000001"},
		{name: "ID が空なら断る", uid: "", wantErr: true},
		{name: "ID が空白だけなら断る", uid: "  ", wantErr: true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			cluster, err := NewCluster(testCase.uid, time.Unix(0, 0))
			if testCase.wantErr {
				if err == nil {
					test.Fatalf("エラーになるはずが、作れました: %+v", cluster)
				}
				return
			}
			if err != nil {
				test.Fatalf("作れるはずが、エラーになりました: %v", err)
			}
			if cluster.ID != 1 {
				test.Errorf("行の ID は常に 1 のはずが %d でした", cluster.ID)
			}
		})
	}
}

func TestCluster_Verify(test *testing.T) {
	cluster, err := NewCluster("uid-a", time.Unix(0, 0))
	if err != nil {
		test.Fatal(err)
	}
	if err := cluster.Verify("uid-a"); err != nil {
		test.Errorf("同じクラスタなら通るはずが、エラーになりました: %v", err)
	}
	if err := cluster.Verify("uid-b"); !errors.Is(err, ErrClusterMismatch) {
		test.Errorf("違うクラスタなら ErrClusterMismatch のはずが %v でした", err)
	}
}
