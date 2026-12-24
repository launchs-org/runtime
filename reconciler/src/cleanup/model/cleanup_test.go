package model

import "testing"

// TestManagedObject_Identified は、ラベルが UUID でないものを、行をたどれないとみなすことを確かめる。
func TestManagedObject_Identified(test *testing.T) {
	for id, want := range map[string]bool{
		"0190a1b2-0000-7000-8000-0000000000a1": true, "": false, "web": false, "{0190a1b2-0000-7000-8000-0000000000a1}": false,
	} {
		if got := (ManagedObject{OwnerID: id}).Identified(); got != want {
			test.Errorf("%q は %v のはずが %v でした", id, want, got)
		}
	}
}

// TestExistingIDs_Has は、種類ごとに、対応する表の ID だけを見ることを確かめる。
func TestExistingIDs_Has(test *testing.T) {
	ids := ExistingIDs{Tenants: map[string]bool{"t": true}, Workloads: map[string]bool{"w": true}, Volumes: map[string]bool{"v": true}, Routes: map[string]bool{"r": true}}
	owners := map[ManagedKind]string{
		ManagedTenant: "t", ManagedLongRunning: "w", ManagedJob: "w", ManagedService: "w", ManagedVolume: "v", ManagedRoute: "r",
	}
	for kind, owner := range owners {
		for _, id := range []string{"t", "w", "v", "r"} {
			if got := ids.Has(ManagedObject{Kind: kind, OwnerID: id}); got != (id == owner) {
				test.Errorf("%s の %q は %v のはずが %v でした", kind, id, id == owner, got)
			}
		}
	}
	if !ids.Has(ManagedObject{Kind: "Unknown", OwnerID: "x"}) {
		test.Error("知らない種類は、消さないよう、あるとみなすはずです")
	}
}
