package model

import "testing"

// TestWorkloadID_String は、ID の文字列がそのまま返ることを確かめる。
func TestWorkloadID_String(test *testing.T) {
	id := WorkloadID("0190a1b2-0000-7000-8000-000000000002")
	if id.String() != "0190a1b2-0000-7000-8000-000000000002" {
		test.Errorf("ID の文字列が違います: %s", id.String())
	}
}

// TestWorkloadID_OwnedBy は、managed-by と workload-id の両方が合うときだけ自分のものと判定することを確かめる。
func TestWorkloadID_OwnedBy(test *testing.T) {
	id := WorkloadID("w-1")
	cases := []struct {
		name   string
		labels map[string]string
		want   bool
	}{
		{"両方が合う", map[string]string{LabelManagedBy: ManagedByValue, LabelWorkloadID: "w-1"}, true},
		{"workload-id が違う", map[string]string{LabelManagedBy: ManagedByValue, LabelWorkloadID: "w-2"}, false},
		{"managed-by が無い(workload-id だけ合う)", map[string]string{LabelWorkloadID: "w-1"}, false},
		{"managed-by が違う", map[string]string{LabelManagedBy: "helm", LabelWorkloadID: "w-1"}, false},
		{"ラベルが無い", nil, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := id.OwnedBy(testCase.labels); got != testCase.want {
				test.Errorf("%v のはずが %v でした", testCase.want, got)
			}
		})
	}
}
