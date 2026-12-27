package rule

import (
	"slices"
	"testing"
)

// TestNetworkRules_WithAllowed は、追加の宛先の書き方の確認と、並びと重複をそろえることを確かめる。
func TestNetworkRules_WithAllowed(test *testing.T) {
	rules, err := NetworkRules{}.WithAllowed([]string{"zot:5000", "paas:8080", "zot:5000"})
	if err != nil {
		test.Fatal(err)
	}
	if want := []Destination{{"paas", 8080}, {"zot", 5000}}; !slices.Equal(rules.Allowed(), want) {
		test.Errorf("%v のはずが %v", want, rules.Allowed())
	}
	for _, raw := range []string{"zot", "zot:", ":5000", "zot:0", "zot:65536", "Zot:5000", "-zot:5000", "zot:5000:1", "*:5000"} {
		if _, err := (NetworkRules{}).WithAllowed([]string{raw}); err == nil {
			test.Errorf("%q は断るはず", raw)
		}
	}
}
