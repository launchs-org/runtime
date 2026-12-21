package model

import "testing"

// TestWorkloadID_String は、ID の文字列がそのまま返ることを確かめる。
func TestWorkloadID_String(test *testing.T) {
	id := WorkloadID("0190a1b2-0000-7000-8000-000000000002")
	if id.String() != "0190a1b2-0000-7000-8000-000000000002" {
		test.Errorf("ID の文字列が違います: %s", id.String())
	}
}
