package model

import (
	"testing"

	sharedmodel "github.com/launchs-org/shared/model"
)

// TestStaleKey_MadeFor は、同じ版の Instance だけを、鍵を使っているものとみなすことを確かめる。
func TestStaleKey_MadeFor(test *testing.T) {
	key := StaleKey{SpecVersion: 2}
	for version, want := range map[string]bool{"2": true, "1": false, "12": false, "": false} {
		if got := key.MadeFor(map[string]string{sharedmodel.LabelSpecVersion: version}); got != want {
			test.Errorf("版 %q は %v のはずが %v でした", version, want, got)
		}
	}
	if key.MadeFor(nil) {
		test.Error("版のラベルが無いものは、使っているとみなさないはずです")
	}
}
